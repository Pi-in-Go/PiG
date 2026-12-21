// The field mirrors what the terminal has received since its last cursor move.
// Retype from the first difference so an IME can correct an earlier character.
function typedChange(before, after) {
  let i = 0;
  while (i < before.length && before.codePointAt(i) === after.codePointAt(i)) {
    i += before.codePointAt(i) > 0xffff ? 2 : 1;
  }
  const text = after.slice(i).replace(/\r?\n/g, '\r');
  let deleted = 0;
  for (; i < before.length; deleted++) i += before.codePointAt(i) > 0xffff ? 2 : 1;
  return { text, deleted };
}

function single(text) {
  return text.length === 1 || (text.length === 2 && text.codePointAt(0) > 0xffff);
}

const modifiers = new Set(['Shift', 'Control', 'Alt', 'Meta', 'CapsLock', 'AltGraph']);
const buttons = ['left', 'middle', 'right'];

export function bindInput({ area, field, screen, send, positionField, redraw, mode }) {
  const doc = area.ownerDocument;
  const win = doc.defaultView;
  const dialog = area.closest('dialog');
  const removers = [];
  function on(target, type, fn, options) {
    target.addEventListener(type, fn, options);
    removers.push(() => target.removeEventListener(type, fn));
  }

  // Replacing a selected row loses the browser's selection, handles and Copy menu.
  const { rows } = screen;
  let held = false, holdTimer;
  function selected() {
    const selection = win.getSelection();
    if (!selection || selection.isCollapsed || !selection.rangeCount) return;
    const range = selection.getRangeAt(0);
    if (range.intersectsNode(rows)) return range;
  }
  function release() {
    if (!held) return;
    win.clearTimeout(holdTimer);
    held = false;
    send({ type: 'hold', hold: false });
    redraw();
  }
  on(doc, 'selectionchange', () => {
    caretMoved();
    if (!selected()) return release();
    win.clearTimeout(holdTimer);
    if (!held) send({ type: 'hold', hold: true });
    held = true;
    holdTimer = win.setTimeout(release, 15000);
  });
  on(doc, 'copy', event => {
    const range = selected();
    if (!range || !event.clipboardData || !rows.contains(range.commonAncestorContainer)) return;
    const part = doc.createRange();
    let text = '', previous, wrapped;
    for (const row of rows.children) {
      if (!range.intersectsNode(row)) continue;
      if (previous !== undefined) text += wrapped ? previous : previous.trimEnd() + '\n';
      part.selectNodeContents(row);
      if (row.contains(range.startContainer)) part.setStart(range.startContainer, range.startOffset);
      if (row.contains(range.endContainer)) part.setEnd(range.endContainer, range.endOffset);
      previous = part.toString();
      wrapped = row.hasAttribute('data-wrapped');
    }
    if (previous === undefined) return;
    event.preventDefault();
    event.clipboardData.setData('text/plain', text + previous.trimEnd());
  });

  const apple = /Mac|iPhone|iPad/.test(win.navigator.platform);
  const sticky = { ctrl: false, alt: false };
  const modButtons = dialog.querySelectorAll('[data-mod]');
  let typed = '', composing = false;
  function clear() {
    typed = '';
    if (field.value) field.value = '';
  }
  function focus() {
    field.focus({ preventScroll: true });
  }
  function input(message) {
    stopFling();
    endMenu();
    release();
    send(message);
  }
  function resetMods() {
    if (!sticky.ctrl && !sticky.alt) return;
    sticky.ctrl = sticky.alt = false;
    for (const button of modButtons) button.setAttribute('aria-pressed', 'false');
  }
  function key(key, deleted = 0) {
    if (sticky.ctrl || sticky.alt) {
      key = { ...key, ctrl: sticky.ctrl || !!key.ctrl, alt: sticky.alt || !!key.alt };
      resetMods();
    }
    input(deleted ? { type: 'key', key, deleted } : { type: 'key', key });
    clear();
  }
  function insert(text, deleted) {
    if (text && (sticky.ctrl || sticky.alt)) {
      if (single(text)) {
        const code = /^[a-z]$/i.test(text) ? `Key${text.toUpperCase()}` : /^\d$/.test(text) ? `Digit${text}` : '';
        key({ code, key: text }, deleted);
        return;
      }
      resetMods();
    }
    if (text || deleted) input({ type: 'text', text, deleted });
  }
  function text(value) {
    insert(value, 0);
    clear();
  }
  function changed() {
    const value = field.value;
    const { text, deleted } = typedChange(typed, value);
    typed = value;
    insert(text, deleted);
    if (text.includes('\r') || (!composing && value.length > 500)) clear();
  }
  // Sliding a phone keyboard's space bar moves the caret without an input event.
  function caretMoved() {
    if (doc.activeElement !== field || composing || field.value !== typed) return;
    const { selectionStart, selectionEnd } = field;
    if (selectionStart !== selectionEnd || selectionEnd === typed.length) return;
    for (let i = selectionEnd; i < typed.length; i += typed.codePointAt(i) > 0xffff ? 2 : 1) {
      input({ type: 'key', key: { code: 'ArrowLeft', key: 'ArrowLeft' } });
    }
    clear();
  }
  on(field, 'focus', clear);
  on(field, 'compositionstart', () => { composing = true; });
  on(field, 'compositionend', () => { composing = false; changed(); });
  on(field, 'input', changed);
  on(field, 'paste', event => {
    if (!event.clipboardData) return;
    event.preventDefault();
    input({ type: 'paste', text: event.clipboardData.getData('text/plain') });
    clear();
  });
  on(field, 'keydown', event => {
    const { code, key: name, ctrlKey, shiftKey, altKey, repeat } = event;
    if (event.isComposing || event.keyCode === 229 || name === 'Unidentified' || name === 'Dead' || modifiers.has(name)) return;
    if (shiftKey && name === 'Tab') return;
    if (event.metaKey || (ctrlKey && (code === 'KeyV' || (code === 'KeyC' && (shiftKey || selected()))))) return;
    // Option on Apple keyboards, and AltGr, produce text via the field.
    const printable = single(name);
    const alt = altKey && !(apple && printable);
    if (printable && (event.getModifierState('AltGraph') || (!ctrlKey && !alt && !sticky.ctrl && !sticky.alt))) return;
    event.preventDefault();
    key({ code: code || name, key: name, shift: shiftKey, ctrl: ctrlKey, alt, repeat });
  });
  on(field, 'beforeinput', event => {
    switch (event.inputType) {
      case 'insertLineBreak':
      case 'insertParagraph':
        event.preventDefault();
        key({ code: 'Enter', key: 'Enter' });
        break;
      case 'deleteContentBackward':
        // At the start of an empty field, mobile Backspace won't fire input.
        if (!field.value && !composing) {
          event.preventDefault();
          key({ code: 'Backspace', key: 'Backspace' });
        }
        break;
      case 'historyUndo':
      case 'historyRedo':
        event.preventDefault();
    }
  });
  on(dialog, 'pointerdown', event => {
    if (event.target.closest('[data-key],[data-mod]')) event.preventDefault();
  });
  on(dialog, 'click', event => {
    const button = event.target.closest('[data-key],[data-mod]');
    if (!button) return;
    const { mod, key: name } = button.dataset;
    if (mod) {
      sticky[mod] = !sticky[mod];
      button.setAttribute('aria-pressed', String(sticky[mod]));
    } else {
      key({ code: name, key: name });
    }
    focus();
  });

  let pressed, touch, longPress, fling, remainder = 0;
  function endMenu() {
    field.removeAttribute('data-native-menu');
  }
  function stopFling() {
    if (fling !== undefined) win.cancelAnimationFrame(fling);
    fling = undefined;
  }
  function mouse(action, button, point, count = 1) {
    const box = area.getBoundingClientRect();
    const mouse = {
      action, button, x: point.clientX - box.left, y: point.clientY - box.top,
      width: box.width, height: box.height, cellWidth: screen.cell.width, cellHeight: screen.cell.height,
      shift: !!point.shiftKey, ctrl: !!point.ctrlKey, alt: !!point.altKey,
    };
    for (let i = 0; i < count; i++) send({ type: 'mouse', mouse });
  }
  function scroll(pixels, point) {
    const frame = mode();
    if (!frame) return;
    release();
    remainder += pixels;
    const delta = Math.trunc(remainder / screen.cell.height);
    if (!delta) return;
    remainder -= delta * screen.cell.height;
    const steps = Math.min(Math.abs(delta), 10);
    if (frame.MouseTracking) {
      mouse('press', delta < 0 ? 'wheelUp' : 'wheelDown', point, steps);
    } else if (frame.AlternateScroll) {
      const code = delta < 0 ? 'ArrowUp' : 'ArrowDown';
      for (let i = 0; i < steps; i++) send({ type: 'key', key: { code, key: code } });
    } else {
      send({ type: 'scroll', delta });
    }
  }
  on(area, 'wheel', event => {
    event.preventDefault();
    stopFling();
    const unit = event.deltaMode === 1 ? screen.cell.height : event.deltaMode === 2 ? area.clientHeight : 1;
    scroll(event.deltaY * unit, event);
  }, { passive: false });
  function coast(point, now) {
    if (now - point.time > 80 || Math.abs(point.velocity) < 0.3) return;
    let last = win.performance.now();
    function step(time) {
      const elapsed = Math.max(0, time - last);
      last = time;
      point.velocity *= 0.996 ** elapsed;
      if (Math.abs(point.velocity) < 0.05 || !mode()) {
        fling = undefined;
        return;
      }
      scroll(point.velocity * elapsed, point);
      fling = win.requestAnimationFrame(step);
    }
    fling = win.requestAnimationFrame(step);
  }
  on(area, 'pointerdown', event => {
    stopFling();
    endMenu();
    if (event.pointerType !== 'touch') {
      const button = buttons[event.button];
      if (!button || event.shiftKey || !mode()?.MouseTracking) return;
      event.preventDefault();
      area.setPointerCapture(event.pointerId);
      pressed = button;
      focus();
      mouse('press', button, event);
      return;
    }
    // Never cancel touch-down. A long press needs the browser's native menus.
    win.clearTimeout(longPress);
    touch = undefined;
    if (!event.isPrimary || selected()) return;
    remainder = 0;
    const { clientX, clientY, pointerId, timeStamp } = event;
    touch = { clientX, clientY, pointerId, time: timeStamp, velocity: 0, moved: false, long: false };
    const overText = screen.textAt(clientX, clientY);
    if (!overText) {
      const box = area.getBoundingClientRect();
      field.setAttribute('data-native-menu', '');
      positionField(clientX - box.left - 22, clientY - box.top - 22);
    }
    longPress = win.setTimeout(() => {
      if (selected()) return;
      touch.long = true;
      if (!overText) focus();
    }, 350);
  });
  on(area, 'pointermove', event => {
    if (event.pointerType !== 'touch') {
      if (mode()?.MouseTracking && (!event.shiftKey || pressed)) mouse('motion', pressed, event);
      return;
    }
    if (!touch || touch.pointerId !== event.pointerId || touch.long) return;
    const pixels = touch.clientY - event.clientY;
    if (!touch.moved) {
      if (Math.hypot(event.clientX - touch.clientX, pixels) <= 8) return;
      win.clearTimeout(longPress);
      endMenu();
      // Capture only after the finger moves, so still presses can select words.
      area.setPointerCapture(event.pointerId);
      touch.moved = true;
    }
    touch.velocity = 0.8 * pixels / Math.max(1, event.timeStamp - touch.time) + 0.2 * touch.velocity;
    touch.clientX = event.clientX;
    touch.clientY = event.clientY;
    touch.time = event.timeStamp;
    scroll(pixels, touch);
  });
  on(area, 'pointerup', event => {
    if (event.pointerType !== 'touch') {
      if (pressed && mode()?.MouseTracking) mouse('release', pressed, event);
      pressed = undefined;
      return;
    }
    if (!touch || touch.pointerId !== event.pointerId) return;
    const point = touch;
    touch = undefined;
    win.clearTimeout(longPress);
    if (point.long || selected()) return;
    endMenu();
    if (point.moved) return coast(point, event.timeStamp);
    focus();
    if (mode()?.MouseTracking) {
      mouse('press', 'left', event);
      mouse('release', 'left', event);
    }
  });
  on(area, 'pointercancel', () => {
    win.clearTimeout(longPress);
    if (!touch?.long) endMenu();
    touch = pressed = undefined;
  });
  on(area, 'click', event => {
    if (event.pointerType !== 'touch' && !selected() && !field.hasAttribute('data-native-menu')) focus();
  });
  on(area, 'contextmenu', event => {
    if (event.pointerType === 'touch' || event.shiftKey || field.hasAttribute('data-native-menu') || selected()) return;
    if (mode()?.MouseTracking) event.preventDefault();
  });

  return {
    key, text, release,
    get held() { return held && !!selected(); },
    get menu() { return field.hasAttribute('data-native-menu'); },
    stop() {
      for (const remove of removers) remove();
      win.clearTimeout(holdTimer);
      win.clearTimeout(longPress);
      stopFling();
      endMenu();
      resetMods();
      clear();
      if (held) send({ type: 'hold', hold: false });
      held = false;
    },
  };
}
