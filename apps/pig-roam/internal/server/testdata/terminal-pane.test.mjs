import test from 'node:test';
import assert from 'node:assert/strict';
import { sessionWhere, storedWidth, terminalRoute } from '../static/terminal-pane.js';

test('side route names one existing terminal or the latest, never a ticket or path', () => {
  const pane = '#~side/pi.terminals.pane';
  assert.equal(terminalRoute(pane), '');
  assert.equal(terminalRoute(pane + '/term-19'), 'term-19');
  for (const suffix of ['/term-1/ws', '/term-1?ticket=test', '/../../', '/term-%32', '2']) {
    assert.equal(terminalRoute(pane + suffix), null);
  }
});

test('a session without its own location cannot inherit the last session folder', () => {
  const state = { cwd: 'last', activeSession: {} };
  assert.equal(sessionWhere(state, false).kind, 'loading');
  assert.equal(sessionWhere(state, true).kind, 'nowhere');
  state.activeSession.cwd = 'selected';
  assert.deepEqual(sessionWhere(state, true), { kind: 'somewhere', cwd: 'selected' });
  state.activeSession = null;
  assert.equal(sessionWhere(state, true).cwd, 'last');
});

test('splitter tolerates unavailable storage and ignores nonnumeric CSS', () => {
  for (const value of [null, '', '0', '-1', 'Infinity', '110px', '30; color:red']) {
    assert.equal(storedWidth(() => value), undefined);
  }
  assert.equal(storedWidth(() => { throw new Error('denied'); }), undefined);
  assert.equal(storedWidth(() => '121.5'), 121.5);
});
