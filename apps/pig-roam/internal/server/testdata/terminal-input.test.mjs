import test from 'node:test';
import assert from 'node:assert/strict';
import { bindInput } from '../static/terminal-input.js';

// Each binding has its own event targets, selection and manually advanced clock.
class Target extends EventTarget {
  attrs = new Map();
  setAttribute(name, value) { this.attrs.set(name, value); }
  removeAttribute(name) { this.attrs.delete(name); }
  hasAttribute(name) { return this.attrs.has(name); }
  emit(type, props = {}) {
    const event = new Event(type, { cancelable: true });
    for (const [name, value] of Object.entries(props)) Object.defineProperty(event, name, { value });
    this.dispatchEvent(event);
    return event.defaultPrevented;
  }
}

function fixture(platform = 'Linux') {
  const doc = new Target(), area = new Target(), dialog = new Target(), field = new Target();
  const timers = new Map(), frames = new Set();
  const f = { doc, area, field, sent: [], frame: {}, redraws: 0, frames, captures: [] };
  doc.defaultView = {
    navigator: { platform }, getSelection: () => f.selection,
    setTimeout(fn, ms) { timers.set(fn, ms); return fn; },
    clearTimeout: fn => timers.delete(fn),
    performance: { now: () => 0 },
    requestAnimationFrame(fn) { frames.add(fn); return fn; },
    cancelAnimationFrame: fn => frames.delete(fn),
  };
  f.expire = ms => {
    for (const [fn, delay] of timers) {
      if (delay <= ms) { timers.delete(fn); fn(); }
    }
  };
  field.value = '';
  field.focus = () => {
    if (doc.activeElement === field) return;
    doc.activeElement = field;
    field.emit('focus');
  };
  area.ownerDocument = doc;
  area.closest = () => dialog;
  area.getBoundingClientRect = () => ({ left: 12, top: 8, width: 360, height: 180 });
  area.setPointerCapture = id => f.captures.push(id);
  const ctrl = new Target(), alt = new Target();
  ctrl.dataset = { mod: 'ctrl' };
  alt.dataset = { mod: 'alt' };
  f.ctrl = ctrl;
  dialog.querySelectorAll = () => [ctrl, alt];
  dialog.closest = () => f.button;
  f.press = name => {
    f.button = name === 'ctrl' ? ctrl : name === 'alt' ? alt : { dataset: { key: name } };
    dialog.emit('click');
  };
  f.type = value => {
    field.value = value;
    field.selectionStart = field.selectionEnd = value.length;
    field.emit('input');
  };
  f.down = (code, key, props) => field.emit('keydown', { code, key, getModifierState: () => false, ...props });
  f.pointer = (type, props) => area.emit('pointer' + type, {
    pointerId: 4, pointerType: 'touch', isPrimary: true, clientX: 36, clientY: 80, timeStamp: 0, ...props,
  });
  f.rows = new Target();
  f.binding = bindInput({
    area, field, screen: { rows: f.rows, cell: { width: 9, height: 18 }, textAt: () => f.overText },
    positionField: (x, y) => { f.position = [x, y]; },
    mode: () => f.frame, send: message => f.sent.push(message), redraw: () => f.redraws++,
  });
  return f;
}

test('mobile corrections retype the divergent suffix atomically, once per composition update', () => {
  const f = fixture();
  assert.equal(f.down('', 'Unidentified', { keyCode: 229 }), false);
  f.field.emit('compositionstart');
  f.type('teh');
  f.type('the ');
  f.type('the 𐐀x');
  f.field.value = 'the 𐐁';
  f.field.emit('compositionend');
  f.type('the 𐐁');
  f.type('the 𐐁\n');
  f.type('z');
  assert.deepEqual(f.sent, [
    { type: 'text', text: 'teh', deleted: 0 }, { type: 'text', text: 'he ', deleted: 2 },
    { type: 'text', text: '𐐀x', deleted: 0 }, { type: 'text', text: '𐐁', deleted: 2 },
    { type: 'text', text: '\r', deleted: 0 }, { type: 'text', text: 'z', deleted: 0 },
  ]);
});

test('caret slides count code points; mobile Enter and empty Backspace are keys', () => {
  const f = fixture();
  f.field.focus();
  f.type('a𐐀b');
  f.field.selectionStart = f.field.selectionEnd = 1;
  f.doc.emit('selectionchange');
  for (const inputType of ['deleteContentBackward', 'insertLineBreak', 'historyUndo']) {
    assert.equal(f.field.emit('beforeinput', { inputType }), true);
  }
  assert.deepEqual(f.sent.slice(1).map(m => m.key.key), ['ArrowLeft', 'ArrowLeft', 'Backspace', 'Enter']);
});

test('one-shot modifiers combine on named keys and single characters, not IME words', () => {
  const f = fixture();
  f.press('ctrl');
  f.press('alt');
  assert.equal(f.down('ShiftLeft', 'Shift'), false);
  f.press('ArrowUp');
  assert.equal(f.ctrl.attrs.get('aria-pressed'), 'false');
  f.type('ab');
  f.press('ctrl');
  f.type('ac');
  f.press('alt');
  f.binding.text('word');
  f.type('d');
  assert.deepEqual(f.sent, [
    { type: 'key', key: { key: 'ArrowUp', code: 'ArrowUp', ctrl: true, alt: true } },
    { type: 'text', text: 'ab', deleted: 0 },
    { type: 'key', key: { key: 'c', code: 'KeyC', ctrl: true, alt: false }, deleted: 1 },
    { type: 'text', text: 'word', deleted: 0 }, { type: 'text', text: 'd', deleted: 0 },
  ]);
});

test('Option text and browser shortcuts stay native, paste is distinct from typing', () => {
  const f = fixture('MacIntel');
  assert.equal(f.down('KeyA', 'å', { altKey: true }), false);
  f.type('å');
  assert.equal(f.down('KeyV', 'v', { metaKey: true }), false);
  assert.equal(f.down('KeyV', 'V', { ctrlKey: true, shiftKey: true }), false);
  assert.equal(f.field.emit('paste', { clipboardData: { getData: () => 'a\nb' } }), true);
  f.type('b');
  assert.equal(f.down('KeyC', 'c', { ctrlKey: true }), true);
  assert.deepEqual(f.sent.slice(0, 3), [
    { type: 'text', text: 'å', deleted: 0 }, { type: 'paste', text: 'a\nb' }, { type: 'text', text: 'b', deleted: 0 },
  ]);
  assert.equal(f.sent[3].key.ctrl, true);
});

test('wheel fractions accumulate, alternate scroll sends arrows, tracked wheels are bounded', () => {
  const f = fixture();
  const wheel = deltaY => f.area.emit('wheel', { deltaY, clientX: 33, clientY: 57, ctrlKey: true });
  assert.equal(wheel(-9), true);
  wheel(-9);
  f.frame.AlternateScroll = true;
  wheel(36);
  f.frame.MouseTracking = true;
  wheel(-720);
  assert.deepEqual(f.sent.slice(0, 3), [
    { type: 'scroll', delta: -1 }, ...Array(2).fill({ type: 'key', key: { key: 'ArrowDown', code: 'ArrowDown' } }),
  ]);
  assert.equal(f.sent.length, 13);
  assert.deepEqual(f.sent[3].mouse, {
    button: 'wheelUp', action: 'press', x: 21, y: 49, width: 360, height: 180,
    cellWidth: 9, cellHeight: 18, shift: false, ctrl: true, alt: false,
  });
});

test('tracked mouse captures a drag but Shift allows native selection', () => {
  const f = fixture();
  f.frame.MouseTracking = true;
  const mouse = { pointerType: 'mouse', button: 0 };
  assert.equal(f.pointer('down', { ...mouse, shiftKey: true }), false);
  assert.equal(f.pointer('down', mouse), true);
  f.pointer('move', { ...mouse, clientX: 53 });
  f.pointer('up', mouse);
  assert.deepEqual(f.captures, [4]);
  assert.deepEqual(f.sent.map(m => [m.mouse.action, m.mouse.button, m.mouse.x]), [
    ['press', 'left', 24], ['motion', 'left', 41], ['release', 'left', 24],
  ]);
});

test('long presses leave word selection and blank-space Paste to the browser', () => {
  const f = fixture();
  f.frame.MouseTracking = true;
  f.overText = true;
  assert.equal(f.pointer('down'), false);
  f.expire(350);
  f.pointer('move', { clientY: 20 });
  f.pointer('up');
  assert.equal(f.binding.menu, false);
  f.overText = false;
  f.pointer('down');
  assert.deepEqual(f.position, [2, 50]);
  f.expire(350);
  f.pointer('cancel');
  assert.equal(f.binding.menu, true);
  assert.equal(f.doc.activeElement, f.field);
  assert.equal(f.area.emit('contextmenu', { pointerType: 'touch' }), false);
  assert.deepEqual(f.sent, []);
  assert.deepEqual(f.captures, []);
});

test('a moving finger coasts until typing; teardown cancels pending touch work', () => {
  const f = fixture();
  f.pointer('down');
  f.pointer('move', { timeStamp: 5, clientY: 73 });
  f.pointer('move', { timeStamp: 20, clientY: 44 });
  f.pointer('up', { timeStamp: 25 });
  const [step] = f.frames;
  f.frames.delete(step);
  step(16);
  assert.deepEqual(f.sent, [{ type: 'scroll', delta: 2 }, { type: 'scroll', delta: 1 }]);
  f.type('x');
  assert.equal(f.frames.size, 0);
  f.pointer('down');
  f.binding.stop();
  f.expire(500);
  assert.equal(f.binding.menu, false);
  assert.notEqual(f.doc.activeElement, f.field);
});

test('selection holds cached paint, joins soft wraps and trims padding before copy', () => {
  const f = fixture();
  const lines = ['prefix abc ', 'def   ', 'last   suffix'].map((value, i) => ({
    value, hasAttribute: name => name === 'data-wrapped' && i === 0, contains(node) { return node === this; },
  }));
  f.rows.children = lines;
  f.rows.contains = node => node === f.rows;
  f.selection = { rangeCount: 1, getRangeAt: () => ({
    commonAncestorContainer: f.rows, intersectsNode: node => node === f.rows || lines.includes(node),
    startContainer: lines[0], startOffset: 7, endContainer: lines[2], endOffset: 7,
  }) };
  f.doc.createRange = () => ({
    selectNodeContents(row) { this.value = row.value; },
    setStart(row, i) { this.value = row.value.slice(i); },
    setEnd(row, i) { this.value = row.value.slice(0, i); },
    toString() { return this.value; },
  });
  f.doc.emit('selectionchange');
  assert.equal(f.binding.held, true);
  assert.equal(f.down('KeyC', 'c', { ctrlKey: true }), false);
  let copied;
  assert.equal(f.doc.emit('copy', { clipboardData: { setData: (...args) => { copied = args; } } }), true);
  assert.deepEqual(copied, ['text/plain', 'abc def\nlast']);
  f.expire(15000);
  assert.equal(f.binding.held, false);
  assert.equal(f.redraws, 1);
  f.doc.emit('selectionchange');
  f.selection = null;
  f.doc.emit('selectionchange');
  assert.equal(f.redraws, 2);
  assert.deepEqual(f.sent, [true, false, true, false].map(hold => ({ type: 'hold', hold })));
});
