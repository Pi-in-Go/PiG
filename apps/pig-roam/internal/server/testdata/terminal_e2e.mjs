import assert from 'node:assert/strict';
import fs from 'node:fs';

// Share the isolated workspace and browser process with the workbench suite.
export async function terminalE2E(cdp, baseUrl, workDir) {
  const page = expression => cdp.evaluateInPage(expression);
  async function until(expression) {
    const result = await page(`(async () => {
      const deadline = performance.now() + 15000;
      while (performance.now() < deadline) {
        if (${expression}) return 'ready';
        await new Promise(resolve => setTimeout(resolve, 50));
      }
      return document.querySelector('#terminalStatus')?.textContent + ': ' + document.querySelector('#terminalRows')?.textContent?.trim().slice(-160);
    })()`);
    assert.equal(result, 'ready', `${expression}: ${result}`);
  }
  async function key(code, key = code) {
    await cdp.send('Input.dispatchKeyEvent', { type: 'rawKeyDown', code, key });
    await cdp.send('Input.dispatchKeyEvent', { type: 'keyUp', code, key });
  }
  const click = selector => page(`document.querySelector(${JSON.stringify(selector)}).click()`);
  const command = async text => {
    await cdp.send('Input.insertText', { text });
    await key('Enter');
  };
  const focused = `document.activeElement.id === 'terminalField' && terminalRows.childElementCount > 2`;
  await cdp.send('Page.navigate', { url: baseUrl + '/classic' });
  await until(`document.querySelector('#terminalBtn')?.onclick && document.querySelector('#activeCwd').textContent === ${JSON.stringify(workDir)}`);
  await click('#terminalBtn');
  await until(focused);
  const first = await page('location.hash');
  assert.match(first, /^#~side\/pi\.terminals\.pane\/term-\d+$/);
  await command(`printf '\\033[2J\\033[H\\033[1m%s%s\\033[0m\\n' 'pig-roam-' 'grid界'`);
  await until(`terminalRows.firstElementChild.textContent.startsWith('pig-roam-grid界')`);
  const geometry = await page(`(() => {
    const canvas = terminalGrid.querySelector('canvas');
    const pixels = canvas.getContext('2d').getImageData(0, 0, 80, 18).data;
    const range = document.createRange();
    range.selectNodeContents(terminalRows.firstElementChild);
    const selection = getSelection();
    selection.removeAllRanges();
    selection.addRange(range);
    return { ink: new Set(new Uint32Array(pixels.buffer)).size, width: terminalList.offsetWidth,
      selected: selection.toString().trim(), wide: terminalRows.querySelector('.terminal-wide')?.textContent };
  })()`);
  assert.ok(geometry.ink > 1);
  assert.equal(geometry.selected, 'pig-roam-grid界');
  assert.equal(geometry.wide, '界');
  await page(`getSelection().removeAllRanges(); terminalSplitter.focus()`);
  await key('ArrowLeft');
  await until(`terminalList.offsetWidth === ${geometry.width + 16} && +terminalSplitter.getAttribute('aria-valuenow') === terminalList.offsetWidth`);
  assert.equal(await page(`+localStorage.getItem('pi.terminals.list-width')`), geometry.width + 16);
  await click('#terminalNew');
  await until(`terminalList.childElementCount === 2 && ${focused}`);
  const second = await page('location.hash');
  assert.notEqual(first, second);
  await click('#terminalList button');
  await until(`location.hash === ${JSON.stringify(first)} && terminalRows.textContent.includes('pig-roam-grid界')`);
  await click('#terminalDialog form button');
  await until(`!terminalDialog.open && !location.hash`);
  await click('#terminalBtn');
  await until(`location.hash === ${JSON.stringify(second)} && ${focused}`);
  await command('exit');
  await until(`!terminalAgain.hidden`);
  await click('#terminalAgain');
  await until(`location.hash !== ${JSON.stringify(second)} && terminalList.childElementCount === 2 && ${focused}`);
  await command(`printf '%s%s\\n' 'server-side ' 'Ghostty'`);
  await until(`terminalRows.textContent.includes('server-side Ghostty')`);
  assert.equal(await page(`terminalDialog.querySelectorAll('[style]').length`), 0);
  if (process.env.TERMINAL_SCREENSHOT) {
    const { data } = await cdp.send('Page.captureScreenshot', { format: 'png' });
    fs.writeFileSync(process.env.TERMINAL_SCREENSHOT, Buffer.from(data, 'base64'));
  }
  await click('#terminalKill');
  await until(`terminalList.childElementCount === 1 && location.hash === ${JSON.stringify(first)}`);
  await click('#terminalKill');
  await until(`terminalList.childElementCount === 0 && !terminalRows.childElementCount`);
  const response = await fetch(baseUrl + '/api/terminals');
  assert.equal((await response.json()).count, 0);
  console.log('TERMINAL_E2E_OK', JSON.stringify(geometry));
}
