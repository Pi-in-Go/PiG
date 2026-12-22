// Node 24: CHROME_BIN=... PIG_ROAM_BIN=... SHOT_DIR=dist/shots node internal/runtime/p4gui/chrome_shell/roam_visual.mjs
// Real server, browser and user input only. All page-side probes are read-only.
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { basename, join, resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';

function required(name) {
  if (!process.env[name]) throw new Error(`Set ${name}`);
  return resolve(process.env[name]);
}
const chromeBin = required('CHROME_BIN');
const roamBin = required('PIG_ROAM_BIN');
const output = required('SHOT_DIR');
mkdirSync(output, { recursive: true });
// The isolated server binds a Unix socket. Its path must not grow with checkout depth.
const scratch = mkdtempSync(join(tmpdir(), 'roam-'));
const [home, profile, work, isolated, tmp] = ['home', 'profile', 'work', 'isolated', 'tmp'].map(name => {
  const dir = join(scratch, name);
  mkdirSync(dir);
  return dir;
});
const host = '127.0.0.1';
const children = [];
// Also stop the two isolated processes on an interrupted run. Completed PNGs
// and results from previous viewports live outside this scratch directory.
for (const signal of ['SIGINT', 'SIGTERM']) {
  process.once(signal, () => {
    for (const child of children) child.kill();
    process.exit(signal === 'SIGINT' ? 130 : 143);
  });
}
const report = { failures: [], shots: [], input: [], network: [], console: [] };
let base, socket, width, height, phone, theme, run = 'startup', step = 'launch';
const context = () => ({ run, step });
const fail = (reason, detail) => report.failures.push({ ...context(), reason, detail });
const save = () => writeFileSync(join(output, 'results.json'), JSON.stringify(report, null, 2));

async function port() {
  const listener = createServer().listen(0, host);
  await once(listener, 'listening');
  const { port } = listener.address();
  listener.close();
  await once(listener, 'close');
  return port;
}

function launch(bin, args) {
  // Do not inherit provider keys, login sessions, shell configuration or real home directories.
  const child = spawn(bin, args, {
    cwd: work, stdio: ['ignore', 'ignore', 'pipe'],
    env: {
      HOME: home, TMPDIR: tmp, PATH: '/usr/bin:/bin:/usr/sbin:/sbin:/usr/local/bin',
      PIG_NODE: process.execPath,
      SHELL: '/bin/sh', LANG: 'en_US.UTF-8', TZ: 'UTC', GIT_TERMINAL_PROMPT: '0',
      HTTP_PROXY: 'http://127.0.0.1:1', HTTPS_PROXY: 'http://127.0.0.1:1', NO_PROXY: host,
    },
  });
  child.on('error', error => { child.launchError = error; });
  child.stderr.resume();
  children.push(child);
}

async function until(label, probe, timeout = 3000) {
  const deadline = Date.now() + timeout;
  do {
    for (const child of children) {
      if (child.launchError) throw child.launchError;
      if (child.exitCode !== null || child.signalCode) throw new Error(`${basename(child.spawnfile)} exited: ${child.signalCode ?? child.exitCode}`);
    }
    const found = await probe();
    if (found) return found;
    await delay(60);
  } while (Date.now() < deadline);
  throw new Error(`Timed out: ${label}`);
}

function ready(url) {
  return until(url, async () => {
    const response = await fetch(url, { redirect: 'error', signal: AbortSignal.timeout(1500) }).catch(() => null);
    if (response?.ok) return response;
    await response?.body?.cancel();
  }, 30000);
}

function checkLeftReads() {
  report.network.forEach((item, at) => {
    if (item.left && !report.network.slice(at + 1).some(later => later.run === item.run && later.path === item.path &&
      later.status === 200 && !later.error)) report.failures.push({ run: item.run, step: item.step, reason: 'Read cancelled and never repeated', detail: item });
  });
}

let sequence = 0;
const pending = new Map();
function send(method, params = {}) {
  return new Promise((resolve, reject) => {
    const id = ++sequence;
    const timer = setTimeout(() => {
      pending.delete(id);
      reject(new Error(`CDP timeout: ${method}`));
    }, 12000);
    pending.set(id, ({ result, error }) => {
      clearTimeout(timer);
      pending.delete(id);
      if (error) reject(new Error(`${method}: ${error.message}`));
      else resolve(result);
    });
    socket.send(JSON.stringify({ id, method, params }));
  });
}

let workspacePrompt = 'unopened';
// Holds the answers Home waits for, so that its loading state is painted.
let hold = 0;
const requests = new Map();
function event(method, p) {
  switch (method) {
    case 'Fetch.requestPaused': {
      const url = new URL(p.request.url);
      const mutation = !['GET', 'HEAD', 'OPTIONS'].includes(p.request.method);
      const denied = url.origin !== base || p.request.method === 'DELETE' ||
        (mutation && /\/(providers|secrets|sign-ins|oauth|login-import|terminals|sign-out)(\/|$)/.test(url.pathname));
      if (denied) fail('Blocked unexpected request', [p.request.method, url.origin, url.pathname]);
      const held = hold && ['/api/providers', '/api/coding/projects', '/api/things', '/api/p4/chrome/state'].includes(url.pathname);
      const resume = held ? delay(hold).then(() => send('Fetch.continueRequest', { requestId: p.requestId })) : denied ? send('Fetch.failRequest', { requestId: p.requestId, errorReason: 'BlockedByClient' })
        : send('Fetch.continueRequest', { requestId: p.requestId });
      resume.catch(error => fail('Request interception', error.message));
      break;
    }
    case 'Network.requestWillBeSent': {
      const url = new URL(p.request.url);
      if (!['http:', 'https:'].includes(url.protocol)) break;
      const item = { ...context(), method: p.request.method, path: url.pathname };
      report.network.push(item);
      requests.set(p.requestId, item);
      break;
    }
    case 'Network.responseReceived': {
      const item = requests.get(p.requestId);
      if (!item) break;
      const { status, mimeType, headers } = p.response;
      Object.assign(item, { status, mimeType });
      if (status >= 400 || (p.type === 'Stylesheet' && mimeType !== 'text/css')) fail('HTTP response', item);
      if (p.type === 'Document' && item.path === '/') {
        const csp = Object.entries(headers).find(([key]) => key.toLowerCase() === 'content-security-policy')?.[1] ?? '';
        item.strictCSP = /style-src\s+'self'/.test(csp) && /script-src\s+'self'/.test(csp) && !/unsafe-(inline|eval)/.test(csp);
        if (!item.strictCSP) fail('Missing or weak document CSP', item);
      }
      break;
    }
    case 'Network.loadingFailed': {
      const item = requests.get(p.requestId) ?? { ...context(), type: p.type };
      Object.assign(item, { error: p.errorText, blocked: p.blockedReason, cancelled: p.canceled });
      // A view that is left ends its own read. That is no failure if the page reads the same thing again later.
      if (p.canceled && !p.blockedReason && item.method === 'GET') item.left = true;
      else fail('Network failure', item);
      requests.delete(p.requestId);
      break;
    }
    case 'Network.loadingFinished': requests.delete(p.requestId); break;
    case 'Network.webSocketFrameError': fail('Socket error', p.errorMessage); break;
    case 'Runtime.exceptionThrown': fail('Page exception', p.exceptionDetails.exception?.description ?? p.exceptionDetails.text); break;
    case 'Runtime.consoleAPICalled': {
      const text = p.args.map(arg => arg.description ?? arg.value).join(' ').slice(0, 1000);
      report.console.push({ ...context(), level: p.type, text });
      if (['error', 'assert'].includes(p.type) || /content security policy|\bcsp\b/i.test(text)) fail('Console', text);
      break;
    }
    case 'Log.entryAdded': {
      const { source, level, text } = p.entry;
      report.console.push({ ...context(), source, level, text });
      if (level === 'error' || source === 'security' || /content security policy|\bcsp\b/i.test(text)) fail('Browser log', text);
      break;
    }
    case 'Audits.issueAdded': if (p.issue.code === 'ContentSecurityPolicyIssue') fail('CSP violation', p.issue.details); break;
    case 'Page.javascriptDialogOpening': {
      const expected = workspacePrompt === 'requested' && p.type === 'prompt' && p.message.startsWith('Switch Workspace');
      if (expected) workspacePrompt = 'opened';
      else fail('Unexpected dialog', p.type);
      send('Page.handleJavaScriptDialog', { accept: false }).catch(error => fail('Dialog dismissal', error.message));
      break;
    }
    case 'Page.javascriptDialogClosed':
      if (workspacePrompt === 'opened' && !p.result) {
        workspacePrompt = 'dismissed';
        report.input.push({ ...context(), prompt: 'Switch Workspace', accepted: false });
      } else fail('Unexpected dialog outcome', p.result);
      break;
    case 'Page.windowOpen': fail('Unexpected popup'); break;
  }
}

async function start() {
  const serverPort = await port();
  base = `http://${host}:${serverPort}`;
  launch(roamBin, ['server', '--host', host, '--port', String(serverPort), '--isolated-root', isolated, '--cwd', work]);
  const health = await (await ready(`${base}/api/health`)).json();
  if (health.chordActive === false) throw new Error("Chord inactive: check the Node runtime and plugin startup");
  // Create a real project through the API in this run's disposable workspace.
  const project = await fetch(`${base}/api/coding/projects`, {
    method: 'POST', headers: { Origin: base, 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: 'Workspace', folder: work }),
  });
  if (project.status !== 201) throw new Error(`Project setup: ${project.status}`);
  await project.body.cancel();
  const debugPort = await port();
  launch(chromeBin, [
    ...(basename(chromeBin).includes('headless-shell') ? [] : ['--headless=new']),
    '--disable-background-networking', '--disable-component-update', '--disable-sync', '--disable-extensions',
    '--no-first-run', '--no-default-browser-check', '--use-mock-keychain', '--password-store=basic',
    '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1', '--proxy-server=http://127.0.0.1:1',
    `--remote-debugging-address=${host}`, `--remote-debugging-port=${debugPort}`, `--user-data-dir=${profile}`, 'about:blank',
  ]);
  const target = await until('isolated Chromium page', async () => {
    const targets = await (await ready(`http://${host}:${debugPort}/json/list`)).json();
    return targets.find(t => t.type === 'page' && t.url === 'about:blank');
  }, 30000);
  socket = new WebSocket(target.webSocketDebuggerUrl);
  socket.onmessage = ({ data }) => {
    const message = JSON.parse(data);
    if (message.id) pending.get(message.id)?.(message);
    else event(message.method, message.params);
  };
  socket.onclose = () => { for (const finish of pending.values()) finish({ error: { message: 'Disconnected' } }); };
  await once(socket, 'open');
  for (const domain of ['Page', 'Runtime', 'Log', 'Network', 'Audits']) await send(`${domain}.enable`);
  await send('Network.setCacheDisabled', { cacheDisabled: true });
  await send('Fetch.enable', { patterns: [{ urlPattern: 'http://*' }, { urlPattern: 'https://*' }] });
}

// Evaluate observations, never setters, synthetic events, storage mutations or injected page helpers.
async function observe(fn, ...args) {
  const expression = `(${fn})(${args.map(arg => JSON.stringify(arg)).join(',')})`;
  const { result, exceptionDetails } = await send('Runtime.evaluate', {
    expression, returnByValue: true, awaitPromise: true, allowUnsafeEvalBlockedByCSP: false,
  });
  if (exceptionDetails) throw new Error(exceptionDetails.exception?.description ?? exceptionDetails.text);
  return result.value;
}
function settle() {
  return observe(async () => {
    await document.fonts.ready;
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    await Promise.allSettled(document.getAnimations().filter(a => a.playState === 'running' &&
      a.effect?.getComputedTiming().endTime <= 1500).map(a => a.finished));
  });
}
function locate(selector) {
  const elements = [...document.querySelectorAll(selector)].filter(el =>
    el.checkVisibility({ opacityProperty: true, visibilityProperty: true }) && el.getClientRects().length);
  if (!elements.length) return null;
  const el = elements[0];
  const { left, top, width, height } = el.getBoundingClientRect();
  const x = Math.floor(left + width / 2), y = Math.floor(top + height / 2);
  const hit = document.elementFromPoint(x, y);
  return {
    x, y, width, height, count: elements.length, action: el.dataset.roamAction,
    disabled: el.matches(':disabled, [aria-disabled=true]') || !!el.closest('[inert]'),
    hit: el.contains(hit), top: hit?.localName + '.' + hit?.getAttribute('class'),
    label: el.getAttribute('aria-label') || el.title || el.textContent.trim().slice(0, 64),
  };
}
const visible = selector => observe(locate, selector);
const expect = (selector, timeout) => until(selector, () => visible(selector), timeout);
const absent = selector => until(`closed ${selector}`, async () => !(await visible(selector)));
const action = id => `[data-roam-action="${id}"]`;
const view = id => `[data-roam-view="${id}"]`;
const panel = id => `[data-roam-panel="${id}"]`;
const header = id => `.roam-header ${action(id)}`;
const floor = id => `[data-roam-home] ${action(id)}`;
const inside = id => `[data-roam-panel] ${action(id)}`;
const homeMode = mode => `[data-roam-home][data-roam-mode="${mode}"]`;
const coding = view('gui-coding-app');
const transcript = view('gui-transcript-session');
const hub = view('gui-auth-providers-hub');
const inspector = '[data-roam-inspector]';

async function press({ x, y }) {
  if (phone) {
    await send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] });
    await send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
  } else {
    for (const type of ['mousePressed', 'mouseReleased']) {
      await send('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: 1 });
    }
  }
}
async function click(selector, next) {
  let target = await expect(selector);
  if (!target.hit) {
    const { root } = await send('DOM.getDocument', { depth: 0 });
    const { nodeId } = await send('DOM.querySelector', { nodeId: root.nodeId, selector });
    await send('DOM.scrollIntoViewIfNeeded', { nodeId });
    await settle();
    target = await expect(selector);
  }
  if (!phone && target.hit) {
    await send('Input.dispatchMouseEvent', { type: 'mouseMoved', x: target.x, y: target.y });
    target = await expect(selector);
  }
  const entry = { ...context(), selector, ...target };
  report.input.push(entry);
  if (!target.hit || target.disabled || target.count !== 1) throw new Error(`Unusable control ${JSON.stringify(entry)}`);
  if (phone && (target.height < 44 || target.width < 44)) fail('Small touch target', entry);
  await press(target);
  entry.pressed = true;
  if (next) await expect(next);
}
async function key(key, modifiers = 0) {
  const code = /^\d$/.test(key) ? `Digit${key}` : key.length === 1 ? `Key${key.toUpperCase()}` : key;
  const vk = { Escape: 27, Tab: 9, Enter: 13, Backspace: 8, ArrowDown: 40, ArrowUp: 38, ArrowRight: 39, ArrowLeft: 37 }[key] ?? key.toUpperCase().charCodeAt(0);
  report.input.push({ ...context(), key, modifiers });
  for (const type of ['rawKeyDown', 'keyUp']) {
    await send('Input.dispatchKeyEvent', { type, key, code, windowsVirtualKeyCode: vk, modifiers });
  }
}
async function close(escape = false) {
  if (escape) await key('Escape');
  else await click(inside('close'));
  await absent('[data-roam-panel]');
}

function audit() {
  const all = selector => [...document.querySelectorAll(selector)];
  const shown = selector => all(selector).filter(el => el.checkVisibility({ opacityProperty: true, visibilityProperty: true }));
  const describe = el => el.localName + (el.id ? '#' + el.id : '') + (el.classList.length ? '.' + [...el.classList].join('.') : '');
  const rect = el => {
    const { x, y, width, height } = el.getBoundingClientRect();
    return { el: describe(el), x, y, width, height, scroll: [el.scrollWidth, el.scrollHeight] };
  };
  const overflow = [];
  const layout = shown('html, body, .roam-frame, .roam-header, .roam-main, .roam-stage, .roam-panel-body, [data-roam-panel], [data-roam-home], [data-roam-view], [data-roam-inspector], .pgc-inset, .pgc-start-composer, .pgc-composer-footer, .pg-tr-composer, .pg-tr-composer-input-row, .gap-hub, .pg-cs-plugins-page, .roam-tabs');
  for (const el of layout) {
    const r = el.getBoundingClientRect();
    if (el.scrollWidth > el.clientWidth + 1 || r.left < -1 || r.right > innerWidth + 1 ||
        (el.matches('html, body, .roam-frame, .roam-header, .roam-main, [data-roam-panel]') &&
        (r.top < -1 || r.bottom > innerHeight + 1 || el.scrollHeight > el.clientHeight + 1 && !/auto|scroll/.test(getComputedStyle(el).overflowY)))) {
      overflow.push(rect(el));
    }
  }
  // Controls of the shell's own views; a checkbox is reached through its label.
  const small = innerWidth >= 768 ? [] : shown(':is(.gap-section, .gap-hub, .gcs-palette, .gcs-keys, .gcs-search, .onb-panel, .onb-tour, .pg-cs-splits-root) :is(button, select, input:not([type="checkbox"]), .gap-check-label, .gap-step-link)')
    .filter(el => !el.disabled).map(rect).filter(r => r.height < 44 || r.width < 44);
  return {
    small, viewport: [innerWidth, innerHeight], theme: document.documentElement.dataset.theme,
    route: window.__pigRoamShell?.getState()?.activeRoute,
    background: getComputedStyle(document.documentElement).getPropertyValue('--bg').trim(),
    themeColor: all('meta[name="theme-color"]').find(meta => !meta.media || matchMedia(meta.media).matches)?.content,
    floor: shown('[data-roam-home]').map(el => el.dataset.roamMode),
    panels: shown('[data-roam-panel]').map(el => el.dataset.roamPanel),
    views: shown('[data-roam-view]').map(el => el.dataset.roamView),
    actions: shown('[data-roam-action]').filter(el => !el.disabled).map(el => el.dataset.roamAction),
    focus: describe(document.activeElement), layout: layout.map(rect), overflow,
    shell: ['.roam-frame', 'header.roam-header.pig-roam-chrome-bar', 'main.roam-main'].map(selector => all(selector).length),
    inline: all('[style]').map(el => ({ el: describe(el), attributes: el.getAttribute('style') })),
    brokenSheets: all('link[rel="stylesheet"]').filter(el => !el.disabled && !el.sheet?.cssRules.length).map(el => new URL(el.href).pathname),
    errors: shown('[data-roam-view] > [role=alert], [data-files-failed], [data-auth-error], [data-auth-denied], .gap-error, [data-readiness-auth-alert], [data-plugins-phase="refresh_error"]')
      .map(el => el.innerText.trim()).filter(Boolean),
    labels: document.body.innerText.match(/\b(?:piggy|pi roam|p4(?:__|\b))|\[object Object\]/gi) ?? [],
    renderError: /plugin render error|failed to render view/i.test(document.body.innerText),
  };
}
async function shot(name) {
  await settle();
  const file = `${run}-${name}.png`;
  const { data } = await send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false });
  writeFileSync(join(output, file), Buffer.from(data, 'base64'));
  const state = await observe(audit);
  report.shots.push({ ...context(), file, ...state });
  for (const field of ['small', 'inline', 'overflow', 'brokenSheets', 'errors', 'labels']) if (state[field].length) fail(field, { file, evidence: state[field] });
  const canvas = theme === 'dark' ? '#101c1a' : '#ffffff';
  if (state.themeColor !== canvas) fail('Browser chrome does not match canvas', file);
  if (state.viewport[0] !== width || state.viewport[1] !== height || state.theme !== theme || state.background !== canvas ||
      state.shell.some(count => count !== 1) || state.floor.length > 1 || state.panels.length > 1 || state.renderError) fail('Invalid frame', file);
  return state;
}

// What is on Home stays in place when its data arrives after the first paint.
async function steadyHome(mode) {
  hold = 400;
  try {
    const { errorText } = await send('Page.navigate', { url: `${base}/` });
    if (errorText) throw new Error(errorText);
    await expect(homeMode('loading'), 20000);
    await expect(floor('tour'));
    await expect(homeMode(mode), 20000);
    await settle();
    const shifts = await observe(async () => {
      const found = [];
      const observer = new PerformanceObserver(list => {
        for (const { hadRecentInput, value, sources } of list.getEntries()) {
          if (!hadRecentInput) found.push([value, ...sources.map(({ node, previousRect: a, currentRect: b }) => [node?.className, a.y, b.y])]);
        }
      });
      observer.observe({ type: 'layout-shift', buffered: true });
      await new Promise(resolve => setTimeout(resolve, 200));
      observer.disconnect();
      return found;
    });
    if (shifts.length) fail('Layout shift on Home', { mode, shifts });
  } finally {
    hold = 0;
  }
}

async function load(mode = 'first') {
  const { errorText } = await send('Page.navigate', { url: `${base}/` });
  if (errorText) throw new Error(errorText);
  await expect(homeMode(mode), 20000);
  await expect(header('theme'));
  const current = await observe(() => document.documentElement.dataset.theme);
  if (current !== theme) await click(header('theme'), `html[data-theme="${theme}"]`);
}
async function scenario(name, perform) {
  step = name;
  try {
    await perform();
    return true;
  } catch (error) {
    fail(error.message);
    await shot(`${name}-failure`).catch(error => fail('Failure capture', error.message));
    return false;
  }
}

async function corner() {
  await click(header('me'), panel('me'));
  await shot('me');
  await close(true);
  await expect(`${header('me')}:focus`);
  for (const [id, target] of [
    ['plugins', `${view('gui-chrome-shell.plugins')} [data-chrome-plugins]`],
    ['keys', `${hub} [data-secret-key-input]`],
    ['help', panel('help')], ['sign-ins', '[data-auth-sign-ins]'],
    ['preferences', `${view('gui-auth-preferences')} [data-pref-theme]`],
  ]) {
    await click(header('me'), panel('me'));
    await click(inside(id), target);
    await shot(`me-${id}`);
    if (id === 'plugins') {
      await click('[data-chrome-add-plugin]', '[data-chrome-add-plugin-panel]');
      await shot('add-plugin');
      await click('[data-chrome-add-plugin]');
      await absent('[data-chrome-add-plugin-panel]');
      const count = await observe(() => document.querySelectorAll('[data-chrome-plugin]').length);
      if (!count) throw new Error('Empty plugin list');
      for (let i = 1; i <= count; i++) {
        await click(`[data-chrome-plugin]:nth-child(${i} of [data-chrome-plugin])`, '[data-chrome-plugin-sheet]');
        if (i === 1) await shot('plugin-details');
        if (i === count) await key('Escape');
        else await click('[data-sheet-close]');
        await absent('[data-chrome-plugin-sheet]');
      }
    }
    await close();
  }
}
async function openSettings() {
  await click(header('me'), panel('me'));
  await click(inside('settings'), panel('settings'));
}
async function settings() {
  await openSettings();
  await shot('settings');
  await click(inside('keys'), `${hub} [data-secret-value-input][type=password]`);
  await shot('providers');
  for (const [tab, content] of [['auth', '[data-auth-sign-ins]'], ['import', '[data-login-import]'], ['preferences', '[data-pref-theme]'], ['providers', '[data-secret-key-input]']]) {
    await click(`${hub} [data-gap-tab="${tab}"]`, `${hub} ${content}`);
    await shot(`auth-${tab}`);
  }
  await close();
  for (const [id, target] of [
    ['oauth', `${view('gui-auth-providers-oauth')} [data-oauth-providers]`],
    ['sign-ins', `${view('gui-auth-sign-ins')} [data-auth-sign-ins]`],
    ['preferences', `${view('gui-auth-preferences')} [data-pref-theme]`],
    ['policy', '[data-chrome-policy-status]'], ['admin', '[data-control-panel]'], ['plugins', '[data-chrome-plugins]'],
  ]) {
    await openSettings();
    await click(inside(id), target);
    await shot(`settings-${id}`);
    await close();
  }
}
async function preferences() {
  await openSettings();
  const scale = () => observe(() => document.querySelector('[data-text-size-reset]').textContent);
  const initial = await scale();
  await click('[data-text-size-inc]');
  if (await scale() === initial) fail('Text size failed to increase');
  await click('[data-text-size-dec]');
  if (await scale() !== initial) fail('Text size failed to decrease');
  await click('[data-text-size-inc]');
  await click('[data-text-size-reset]');
  if (await scale() !== '100%') fail('Text size failed to reset');
  const language = 'select[data-preference-choice="language"]';
  await click(language);
  await key('Escape');
  if (await visible(panel('settings'))) await close();
}
async function tour() {
  await click(floor('tour'), `${view('gui-onboarding-tour')} [data-tour-stage]`);
  await shot('tour');
  await key('Tab');
  await expect('[data-tour-stage]:focus');
  await key('ArrowRight');
  await expect('[data-tour-dot="1"][aria-selected=true]');
  await key('ArrowLeft');
  await expect('[data-tour-dot="0"][aria-selected=true]');
  await click('[data-tour-next]', '[data-tour-dot="1"][aria-selected=true]');
  await click('[data-tour-prev]', '[data-tour-dot="0"][aria-selected=true]');
  for (const region of ['rail', 'center', 'bottom', 'inspector', 'extensions', 'overlay']) {
    await click(`[data-stage-region="${region}"]`, `[data-active-region="${region}"]`);
  }
  await click('[data-tour-dot="3"]', '[data-active-region="inspector"]');
  await click('[data-tour-skip]', '[data-tour-status="skipped"]');
  await click('[data-tour-status] [data-tour-restart]', '[data-tour-dot="0"][aria-selected=true]');
  await click('[data-tour-dot]:last-child');
  await click('[data-tour-next]', '[data-tour-status="completed"]');
  await shot('tour-done');
  await click('[data-tour-status] button:not([data-tour-restart])', '[data-onboarding-checklist]');
  await close();
}
async function checklist() {
  await click(floor('checklist'), `${view('gui-onboarding-checklist')} [data-onboarding-checklist]`);
  await click('[data-readiness-refresh]:enabled', '[data-readiness-status]:not([data-readiness-status="loading"])');
  await shot('checklist');
  await click('[data-show-around-trigger]', '[data-tour-stage]');
  await close();
  await key('k', 2);
  await expect(`${panel('palette')} input:focus`);
  await send('Input.insertText', { text: 'Tour & Setup' });
  await click(`${inside('command')}[aria-label="Tour & Setup"]`, '[data-onb-tab="tour"]');
  await click('[data-onb-tab="tour"]', '[data-tour-stage]');
  await click('[data-onb-tab="checklist"]', '[data-onboarding-checklist]');
  await expect('[data-readiness-status]:not([data-readiness-status="loading"])');
  await shot('setup-tabs');
  await close();
}
async function onboardingLinks() {
  // Exercise real tour/checklist destinations, including the handoff to
  // a pane instead of a sheet. Never activate the forms in those views.
  const targets = [
    ['tour', '0', `${coding} [data-coding-sidebar]`],
    ['tour', '1', `${hub} [data-secret-key-input]`],
    ['tour', '2', '[data-terminals-pane]'],
    ['tour', '3', '[data-files-rows]'],
    ['tour', '4', `${panel('gui-ops')} ${view('gui-ops')}:not(:empty)`],
    ['tour', '5', panel('settings')],
    ['checklist', 'providers', `${hub} [data-secret-key-input]`],
    ['checklist', 'workspace', `${coding} [data-coding-sidebar]`],
    ['checklist', 'health', panel('settings')],
    ['checklist', 'things', '[data-things-row]'],
  ];
  for (const [id, item, target] of targets) {
    await click(header('me'), panel('me'));
    await click(inside('help'), panel('help'));
    await click(inside(id), view(`gui-onboarding-${id}`));
    if (id === 'tour') {
      const dot = `[data-tour-dot="${item}"]`;
      await click(dot, `${dot}[aria-selected=true]`);
      await click('[data-tour-jump]', target);
    } else {
      await click(`[data-check-action="${item}"]`, target);
    }
    await shot(`${id}-link-${item}`);
    if (await visible('[data-roam-panel]')) await close();
    if (!(await visible('[data-roam-home]'))) await click(header('home'), homeMode('first'));
  }
}
async function palette() {
  await key('k', 2);
  const search = `${panel('palette')} input[type=search]`;
  await expect(`${search}:focus`);
  await send('Input.insertText', { text: 'Transcript' });
  const result = `${inside('command')}[aria-label="Transcript"]`;
  await expect(result);
  await key('ArrowDown');
  await key('ArrowUp');
  await expect(`${result}[aria-current=true]`);
  await shot('palette');
  await click(result, `${transcript} textarea`);
  await click(header('home'), homeMode('first'));
  if (phone) {
    await click(header('drawer'), panel('drawer'));
    await click(inside('palette'), `${search}:focus`);
  } else {
    await click(header('palette'), `${search}:focus`);
  }
  await close(true);
}
async function apps() {
  await click(header('apps'), panel('apps'));
  await expect(inside('workspace'));
  await shot('apps');
  // The phone apps sheet fills the screen. The drawer leaves an outside strip.
  if (phone) {
    await close();
    await click(header('drawer'), panel('drawer'));
  }
  const point = await observe(id => {
    for (const x of [8, innerWidth - 8]) for (const y of [innerHeight - 8, 8]) {
      const hit = document.elementFromPoint(x, y);
      if (hit?.dataset.roamBackdrop === id) return { x, y, hit: hit.localName };
    }
  }, phone ? 'drawer' : 'apps');
  if (!point) throw new Error('No safe outside hit target for navigation');
  report.input.push({ ...context(), outside: point });
  await press(point);
  await absent('[data-roam-panel]');
  await click(header('apps'), panel('apps'));
  for (const [id, target] of [
    ['coding', coding], ['transcript', `${transcript} textarea`], ['files', '[data-files-rows]'], ['terminals', '[data-terminals-pane]'],
  ]) {
    await click(inside(id), target);
    await click(header('apps'), panel('apps'));
  }
  await click(inside('home'), homeMode('first'));
  for (const [id, target] of [
    ['notes', '[data-snt-section="notes"]'], ['things', '[data-things-row]'],
    ['sessions', panel('sessions')], ['palette', panel('palette')],
  ]) {
    await click(header('apps'), panel('apps'));
    await click(inside(id), target);
    if (id === 'notes') await shot(id);
    await close();
  }
}
async function workspace() {
  const folder = () => observe(() => window.__pigRoamShell.getState().cwd);
  const before = await folder();
  await click(header('apps'), panel('apps'));
  workspacePrompt = 'requested';
  await click(inside('workspace'));
  await until('Switch Workspace prompt dismissed', () => workspacePrompt === 'dismissed');
  await absent('[data-roam-panel]');
  if (await folder() !== before) fail('Workspace changed after cancellation');
}
async function sessions() {
  const active = () => observe(() => window.__pigRoamShell.getState().activeDurableId);
  const previous = await active();
  await click(header('apps'), panel('apps'));
  await click(inside('sessions'), panel('sessions'));
  await shot('sessions');
  await click(inside('new-session'), `${transcript} textarea`);
  const created = await until('new durable conversation', async () => {
    const id = await active();
    return id !== previous && id;
  });
  await shot('new-session');
  await click(`.roam-tabs ${action('sessions')}`, panel('sessions'));
  const current = `${inside('resume-session')}[aria-current=page]`;
  await expect(current);
  const search = '[data-roam-session-search]';
  await click(search, `${search}:focus`);
  await send('Input.insertText', { text: '~' });
  await absent(inside('resume-session'));
  await key('Backspace');
  await expect(current);
  const summaries = await observe(() => [...document.querySelectorAll('.roam-session-list small')].map(row => row.textContent));
  if (new Set(summaries).size !== summaries.length) fail('Indistinguishable conversation activity', summaries);
  await shot('session-list');
  await click(current);
  await absent(panel('sessions'));
  await expect(`${transcript} textarea`);
  if (await active() !== created) fail('Resumed the wrong conversation');
  await shot('resumed');
  await click(header('home'), homeMode('first'));
}
async function inspect() {
  const toggle = action('inspector');
  if (await visible(inspector)) await click(toggle);
  await absent(inspector);
  await click(toggle, inspector);
  const picker = `${inspector} select[data-roam-inspector-picker]`;
  await expect(picker);
  await shot('inspector');
  // Tab to a native select instead of injecting .value or firing an artificial change event.
  for (let i = 0; i < 50 && !(await visible(`${picker}:focus`)); i++) await key('Tab');
  await expect(`${picker}:focus`);
  // Type-ahead works with both native and emulated mobile pickers without
  // relying on a platform-specific popup or activating an arbitrary plugin.
  report.input.push({ ...context(), selector: picker, text: 'auth' });
  for (const text of 'auth') await send('Input.dispatchKeyEvent', { type: 'char', text, key: text });
  await expect(`${inspector} ${hub} [data-secret-key-input]`);
  await shot('inspector-next');
  await click(`${inspector} ${action('close-inspector')}`);
  await absent(inspector);
  await expect(`${toggle}:focus`);
  await key('i', 2);
  await expect(inspector);
  await key('i', 2);
  await absent(inspector);
}
async function panes() {
  await click(floor('coding'), `${coding} [data-coding-first-login-action]`);
  await shot('coding');
  await click(`${coding} [data-coding-first-login-action]`, panel('settings'));
  await click(inside('keys'), `${hub} [data-secret-key-input]`);
  await close();
  if (phone) {
    const railToggle = `.roam-tabs ${action('projects')}`;
    await absent(`${coding} [data-coding-sidebar]`);
    await click(railToggle, `${coding} [data-coding-sidebar]`);
    await shot('coding-rail');
    await click(railToggle, `${coding} [data-coding-start-input]`);
    await absent(`${coding} [data-coding-sidebar]`);
    await click(header('drawer'), panel('drawer'));
    await shot('drawer');
    await click(inside('settings'), panel('settings'));
    await close();
    await click(header('drawer'), panel('drawer'));
    await click(inside('help'), panel('help'));
    await close();
    await click(header('drawer'), panel('drawer'));
    await click(inside('transcript'), `${transcript} textarea`);
    await click(`.roam-tabs ${action('coding')}`, coding);
  } else {
    await click(`${coding} [data-coding-collapse]`, `${coding} [data-coding-sidebar][data-collapsed]`);
    await click(`${coding} [data-coding-collapse]`, `${coding} [data-coding-sidebar]:not([data-collapsed])`);
  }
  const tabs = [
    ['coding', `${coding}:not(:empty)`], ['transcript', `${transcript} textarea`],
    ['files', `${view('files-prompt-main')} [data-files-rows]`], ['terminals', `${view('pi.terminals.pane')} [data-terminals-pane]`],
  ];
  for (const [id, content] of tabs.slice(1)) {
    await click(`.roam-tabs ${action(id)}`, content);
    await shot(id);
    if (id === 'files') {
      const files = view('files-prompt-main');
      for (const index of [2, 3, 4, 1]) {
        const tab = `${files} .pfp-tabs > button:nth-child(${index})`;
        await click(tab, `${tab}.pfp-seg-active`);
        await expect(`${files} .pfp-view-host:not(:empty)`);
      }
    }
    if (id === 'transcript') {
      await click(action('connect'), `${hub} [data-secret-key-input]`);
      await close();
      await click(content, `${content}:focus`);
      await send('Input.insertText', { text: 'Unsent draft' });
      await until('editable transcript', () => observe(sel => document.querySelector(sel)?.value === 'Unsent draft', content));
    }
  }
  await click(`.roam-tabs ${action('coding')}`, coding);
  for (const i of [1, 2, 3, 0]) {
    await key(String(i + 1), 2);
    await expect(tabs[i][1]);
    if (i === 1 && !await observe(sel => document.querySelector(sel).value === 'Unsent draft', tabs[i][1])) {
      fail('Transcript draft lost while switching panes');
    }
  }
  await inspect();
  await click(header('home'), homeMode('first'));
}

async function safeArea() {
  await send('Emulation.setSafeAreaInsetsOverride', { insets: { top: 47, bottom: 34 } });
  try {
    await shot('safe-area');
    const geometry = await observe(() => {
      const header = document.querySelector('.roam-header').getBoundingClientRect();
      const home = document.querySelector('[data-roam-home]').getBoundingClientRect();
      return { headerTop: header.top, bottom: innerHeight - home.bottom };
    });
    if (geometry.headerTop < 47 || geometry.bottom < 34) fail('Unsafe content bounds', geometry);
    await click(header('drawer'), panel('drawer'));
    await shot('safe-drawer');
    await close();
  } finally {
    await send('Emulation.setSafeAreaInsetsOverride', { insets: {} });
    await settle();
  }
}

async function exercise() {
  run = `${width}x${height}-${theme}`;
  phone = width < 768;
  const boot = await scenario('boot', async () => {
    await send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile: phone });
    await send('Emulation.setTouchEmulationEnabled', { enabled: phone });
    await load();
    await until('PiG logos loaded', () => observe(() =>
      ['.roam-header [data-pig-roam-brand] img', '.rh-brand img'].every(selector => {
        const logo = document.querySelector(selector);
        return logo?.naturalWidth > 0 && logo.checkVisibility() && logo.currentSrc === new URL('/logo.png', location.href).href;
      })));
    const initial = await shot('home-first');
    if (initial.route !== 'home' || initial.floor.length !== 1) fail('Root did not open Home', initial.file);
  });
  if (!boot) return;
  const flows = [
    ['steady-first', () => steadyHome('first')],
    ['theme', async () => {
      const other = theme === 'dark' ? 'light' : 'dark';
      const bg = () => observe(() => getComputedStyle(document.documentElement).getPropertyValue('--bg').trim());
      const before = await bg();
      await click(header('theme'), `html[data-theme="${other}"]`);
      if (await bg() === before) fail('Theme did not change canvas token');
      await click(header('theme'), `html[data-theme="${theme}"]`);
    }],
    ...(phone ? [['safe-area', safeArea]] : []),
    ['corner', corner], ['settings', settings], ['preferences', preferences], ['palette', palette], ['apps', apps],
    ...(workspacePrompt === 'unopened' ? [['workspace', workspace]] : []),
    ['things', async () => {
      await click(floor('things'), '[data-roam-panel] [data-things-row]');
      await shot('things');
      await close();
    }],
    ['tour', tour],
    ['checklist', checklist],
    ['keys', async () => {
      await click(floor('keys'), `${hub} [data-secret-key-input]`);
      await shot('keys');
      await close();
    }],
    ...[['copilot', 'github-copilot'], ['claude', 'anthropic'], ['chatgpt', 'openai-codex']].map(([id, provider]) => [id, async () => {
      const sheet = `[data-roam-panel] [data-roam-view][data-roam-provider="${provider}"]`;
      await click(floor(id), sheet);
      // Inspect rather than activating: starting OAuth would contact a real provider.
      const target = await expect(`${sheet} [data-oauth-start="${provider}"][data-oauth-method="oauth"]:focus`);
      if (target.count !== 1 || target.disabled || !target.hit || (phone && Math.min(target.width, target.height) < 44)) {
        fail('Unusable provider sign-in', { provider, target });
      }
      await shot(id);
      await click(inside('keys'), `${hub}:not([data-roam-provider]) [data-secret-key-input]`);
      await close();
    }]),
    ['command-views', commandViews], ['panes', panes], ['sessions', sessions], ['onboarding-links', onboardingLinks], ['returning', returning],
  ];
  for (const [name, fn] of flows) {
    if (!await scenario(name, fn) && !await scenario(`recover-${name}`, () => load())) return;
  }
}

// The views that only the command palette opens, with the keys a real keyboard sends.
async function commandViews() {
  const open = async (title, target) => {
    await key('k', 2);
    await expect(`${panel('palette')} input:focus`);
    await send('Input.insertText', { text: title });
    await click(`${inside('command')}[aria-label="${title}"]`, target);
  };
  await open('Command Menu', '.gcs-palette [role=option]');
  await shot('command-menu');
  await close();
  await open('Workspace & Session Search', '.gcs-search input');
  await click('[data-gcs-scope="files"]', '[data-gcs-scope="files"]:focus');
  await shot('search');
  await close();
  await open('Keyboard Shortcuts', '[data-gcs-rebind]');
  await shot('shortcuts');
  const row = '[data-gcs-key-action]:nth-child(2)';
  await click(`${row} [data-gcs-rebind]`, '[data-gcs-recording]:focus');
  // A chord starts with its modifier, and the frame's own Ctrl+K must not take it.
  await send('Input.dispatchKeyEvent', { type: 'rawKeyDown', key: 'Control', code: 'ControlLeft', windowsVirtualKeyCode: 17, modifiers: 2 });
  await key('k', 2);
  await send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Control', code: 'ControlLeft', windowsVirtualKeyCode: 17 });
  await expect(`${row} [data-gcs-rebind]:focus`);
  const recorded = await observe(sel => [...document.querySelectorAll(sel)].map(cap => cap.textContent).join('+'), `${row} kbd`);
  if (recorded !== 'Mod+K') fail('Shortcut not recorded', recorded);
  await close();
  await open('Pane Splits', '[data-pane-splits] [data-pane-tab]');
  await shot('pane-splits');
  const tab = '[data-pane-splits] [data-pane-tab][aria-selected="false"]';
  if (await visible(tab)) {
    const id = await observe(sel => document.querySelector(sel).dataset.paneTab, tab);
    await click(`[data-pane-tab="${id}"]`, `[data-pane-tab="${id}"]:focus`);
  }
  if (await visible('[data-pane-divider]')) {
    const share = () => observe(() => Number(document.querySelector('[data-pane-divider]').getAttribute('aria-valuenow')));
    for (let i = 0; i < 20 && !(await visible('[data-pane-divider]:focus')); i++) await key('Tab');
    await expect('[data-pane-divider]:focus');
    const before = await share();
    const row = await visible('[data-pane-divider][data-direction="row"]:focus');
    for (let i = 0; i < 2; i++) await key(row ? 'ArrowRight' : 'ArrowDown');
    if (await share() !== before + 10) fail('Divider lost the arrow keys', [before, await share()]);
    // The layout is saved: put the divider back for the next viewport.
    for (let i = 0; i < 2; i++) await key(row ? 'ArrowLeft' : 'ArrowUp');
    if (await share() !== before) fail('Divider did not move back', [before, await share()]);
  }
  await close();
}

async function returning() {
  await click(floor('dismiss'), homeMode('returning'));
  await shot('returning');
  await steadyHome('returning');
  await load('returning');
  await shot('returning-reload');
  const start = report.network.length;
  await click(`${floor('refresh')}:enabled`);
  await until('Home refresh request', () => report.network.slice(start).some(item => item.path === '/api/providers' && item.status === 200));
  await expect(`${floor('refresh')}:enabled`);
  await click(floor('setup'), homeMode('first'));
  await shot('setup-reopened');
  for (const kind of ['thing', 'project']) {
    const rows = `[data-roam-${kind}]`;
    const more = floor(`more-${kind}s`);
    const expand = async () => {
      await expect(`${floor('refresh')}:enabled`);
      if (await visible(more)) await click(more, `${rows}:nth-child(4 of ${rows})`);
    };
    await expand();
    const count = await observe(sel => document.querySelectorAll(sel).length, rows);
    if (!count) throw new Error(`No ${kind} launcher`);
    for (let i = 1; i <= count; i++) {
      if (i > 1) await expand();
      const selector = `${rows}:nth-child(${i} of ${rows})`;
      const item = await observe(sel => document.querySelector(sel).getAttribute('data-roam-thing'), selector);
      await click(selector, `${coding}, [data-roam-panel]`);
      if (await visible(panel('p4-gui-things'))) await expect(`[data-things-row="${item}"][aria-current=true]`);
      if (await visible(panel('gui-chrome-shell.plugins'))) await expect('[data-chrome-plugins-list]');
      await shot(`${kind}-${i}`);
      if (await visible('[data-roam-panel]')) await close();
      else await click(header('home'), homeMode('first'));
    }
  }
}

try {
  await start();
  for ([width, height] of [[1440, 900], [1024, 768], [390, 844]]) {
    for (theme of ['light', 'dark']) {
      await exercise();
      save();
    }
  }
  for (const id of new Set(report.shots.map(item => item.run))) {
    const clicked = new Set(report.input.filter(item => item.run === id && item.pressed).map(item => item.action));
    const exposed = new Set(report.shots.filter(item => item.run === id).flatMap(item => item.actions));
    // The native workspace prompt is exercised once across the matrix.
    const missing = [...exposed].filter(action => action !== 'workspace' && !clicked.has(action));
    if (missing.length) fail('Unexercised actions', { run: id, missing });
  }
  checkLeftReads();
  if (workspacePrompt !== 'dismissed') fail('Workspace cancellation not observed', workspacePrompt);
  if (!report.network.some(item => item.strictCSP)) fail('No document CSP observed');
} catch (error) {
  fail('Driver error', error.stack);
} finally {
  socket?.close();
  for (const child of children.reverse()) {
    if (child.exitCode !== null || child.signalCode || child.launchError) continue;
    const exited = once(child, 'exit');
    child.kill();
    const timer = setTimeout(() => child.kill('SIGKILL'), 3000);
    await exited;
    clearTimeout(timer);
  }
  rmSync(scratch, { recursive: true, force: true });
  save();
  console.log(`${report.shots.length} PNGs, ${report.failures.length} failures: ${join(output, 'results.json')}`);
  if (report.failures.length) {
    console.error(report.failures.slice(0, 10));
    process.exitCode = 1;
  }
}
