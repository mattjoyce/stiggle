// Tests of the page in a real Chrome, with a real server that has its own port:
//
//   node internal/page/test/browser.js [directory for screenshots]
//
// It needs Go, and Chrome (set CHROME if it is not in the usual place).
// `node --test` does not run it, because of its name.
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { launch, sleep, until } from './chrome.js';

const shots = process.argv[2];
if (shots) mkdirSync(shots, { recursive: true });
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-page-'));
const program = path.join(work, process.platform === 'win32' ? 'stiggle.exe' : 'stiggle');
execFileSync('go', ['build', '-o', program, '.'], { cwd: path.join(import.meta.dirname, '../../..'), stdio: 'inherit' });

let server;
let base;
// Usually each start has a new database, so the server has no data.
let starts = 0;
async function startServer(address = '127.0.0.1:0', db = `${++starts}.db`) {
  const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !name.startsWith('STIGGLE_')));
  server = spawn(program, ['serve', '--addr', address, '--db', db], { cwd: work, env, stdio: ['ignore', 'pipe', 'inherit'] });
  const [text] = await once(server.stdout, 'data');
  base = String(text).match(/http:\/\/[\d.]+:\d+/)[0];
}
async function stopServer() {
  const ended = once(server, 'exit');
  server.kill();
  await ended;
}
async function send(method, where, body) {
  const reply = await fetch(`${base}/api/tabs/${where}`, { method, body: body && JSON.stringify({ source: 'worker', ...body }) });
  assert.equal(reply.status, 200, `${method} ${where}: ${await reply.clone().text()}`);
}
const put = (where, body) => send('PUT', where, body);
const log = (tab, text, level = 'info') => send('POST', `${tab}/log`, { text, level });

async function fill() {
  await put('build.linux/reg/files', { type: 'progress', value: 40, total: 200 });
  await put('build.linux/reg/errors', { type: 'counter', set: 3 });
  for (const state of ['idle', 'running', 'ok', 'warn', 'error', 'blocked']) {
    await put(`build.linux/reg/step-${state}`, { type: 'status', state, text: 'An example', source: 'planner' });
  }
  await put('build.linux/reg/branch', { type: 'text', value: 'feature/example' });
  for (let i = 1; i <= 6; i++) await log('build.linux', `Compiled part ${i} of 6`);
  await log('build.linux', 'The disk is 91% full', 'warn');
  await log('build.linux', 'The upload failed with code 2', 'error');
  await put('docs/reg/pages', { type: 'counter', set: 12 });
  await put('notes/reg/note', { type: 'text', value: 'Nothing to do' });
}

const text = (id) => `document.getElementById('${id}').innerText`;
const html = `['Strip', 'Registers', 'Log'].map((id) => document.getElementById(id).innerHTML).join('\\n')`;
const live = `document.getElementById('Connection').hidden && document.querySelectorAll('.cell').length > 0`;
async function show(tab, options) {
  const page = await browser.open(`${base}/#${tab}`, options);
  await until('the page shows values', () => page.evaluate(live));
  return page;
}

const tests = {
  async 'the page shows tabs, values and log lines in less than 1 second (T1)'() {
    const page = await show('build.linux');
    assert.match(await page.evaluate(text('Registers')), /files\s+worker\s+20%\s+40 \/ 200/);
    assert.match(await page.evaluate(text('Log')), /worker The upload failed with code 2/);
    const began = Date.now();
    await put('new-tab/reg/files', { type: 'progress', value: 1, total: 5 });
    await until('the new tab shows', async () => (await page.evaluate(text('Strip'))).includes('new-tab'), 1000);
    console.log(`    a new tab shows after ${Date.now() - began} ms`);
    await page.evaluate(`location.hash = '#new-tab'`);
    await until('the new tab opens', async () => (await page.evaluate(text('Registers'))).includes('1 / 5'), 1000);
    await send('DELETE', 'new-tab');
    await until('the tab goes away', async () => !(await page.evaluate(text('Strip'))).includes('new-tab'));
    clean(page);
  },

  async 'the page asks only its own server, also for the icons of the library (T9)'() {
    const page = await show('build.linux');
    const icons = await page.evaluate(`(async () => {
      const dialog = document.createElement('wa-dialog');
      dialog.label = 'Example';
      document.body.append(dialog);
      dialog.open = true;
      await new Promise((resolve) => setTimeout(resolve, 600));
      const all = (root) => [...root.querySelectorAll('*')].flatMap((e) => [e, ...(e.shadowRoot ? all(e.shadowRoot) : [])]);
      const found = all(document).filter((e) => e.localName === 'wa-icon' && !e.closest('.cell, .badge')).map((e) => [e.library, e.name, !!e.shadowRoot.querySelector('path')].join());
      dialog.remove();
      return found.sort();
    })()`);
    assert.deepEqual(icons, ['default,eraser,true', 'default,table-columns,true', 'default,trash,true', 'system,xmark,true', 'system,xmark,true']);
    const names = ['button', 'dialog', 'icon', 'progress-bar', 'split-panel'];
    assert.deepEqual(await page.evaluate(`${JSON.stringify(names)}.filter((name) => !customElements.get('wa-' + name))`), []);
    const others = page.requests.filter((url) => !url.startsWith(`${base}/`) && !url.startsWith('data:'));
    assert.deepEqual(others, []);
    console.log(`    ${page.requests.length} requests, ${page.requests.filter((url) => url.startsWith('data:')).length} of them data:`);
    clean(page);
  },

  async 'HTML from a writer is text'() {
    const bad = `<img src=x onerror="window['hit']=1"><script>window['hit']=2</script><b>bold</b>`;
    await put('html/reg/value', { type: 'text', value: bad });
    await put('html/reg/state', { type: 'status', state: 'ok', text: bad });
    await log('html', bad);
    // The server corrects names, so change them on the way to the page. A
    // fault in the server must not become a fault in the page.
    const rewrite = ({ url, body }) => {
      if (!url.endsWith('/api/state')) return null;
      const state = JSON.parse(body);
      const tab = state.tabs.find((one) => one.name === 'html');
      for (const name of [bad, '__proto__', `"] a, [x='`]) {
        state.tabs.push({ ...tab, name });
        tab.registers.push({ ...tab.registers[0], name, source: bad, order: 9, type: bad });
        tab.log.push({ ...tab.log[0], id: name, source: name, level: bad });
      }
      return { body: JSON.stringify(state) };
    };
    const page = await show('html', { rewrite });
    await sleep(300);
    assert.equal((await page.evaluate(text('Registers'))).split(bad).length - 1, 2 + 1 + 3 * 2);
    assert.equal((await page.evaluate(text('Log'))).split(bad).length - 1, 4 + 1);
    assert.equal((await page.evaluate(text('Strip'))).split(bad).length - 1, 1);
    assert.equal(await page.evaluate(`document.querySelectorAll('#Strip :is(img, script, b), #Registers :is(img, script, b), #Log :is(img, script, b)').length`), 0);
    await page.evaluate(`document.querySelectorAll('#Strip a')[[...document.querySelectorAll('#Strip a')].findIndex((a) => a.textContent === '__proto__')].click()`);
    await until('the tab __proto__ opens', () => page.evaluate(`document.querySelector('#Strip a[aria-current]')?.textContent === '__proto__'`));
    assert.equal(await page.evaluate('window.hit'), undefined);
    clean(page);
    await send('DELETE', 'html');
  },

  async 'elements, focus and scroll position stay during updates'() {
    const page = await show('build.linux');
    for (let i = 0; i < 40; i++) await put(`build.linux/reg/row-${i}`, { type: 'counter', set: i });
    await until('all rows show', () => page.evaluate(`document.querySelectorAll('.cell').length === 49`));
    await page.evaluate(`(() => {
      window.kept = [...document.querySelectorAll('.cell, .line, #Strip a')];
      document.querySelector('#Strip a').focus();
      document.getElementById('Registers').scrollTop = 60;
      document.getElementById('Log').scrollTop = 0;
    })()`);
    await put('build.linux/reg/files', { type: 'progress', value: 41, total: 200 });
    await put('a-first/reg/x', { type: 'counter', set: 1 });
    await log('build.linux', 'One more line');
    await until('the update shows', async () => (await page.evaluate(text('Registers'))).includes('41 / 200'));
    await until('the line shows', async () => (await page.evaluate(text('Log'))).includes('One more line'));
    assert.deepEqual(await page.evaluate(`[kept.every((e) => e.isConnected), document.activeElement === kept.find((e) => e.localName === 'a'),
      document.getElementById('Registers').scrollTop, document.getElementById('Log').scrollTop]`), [true, true, 60, 0]);
    clean(page);
    await send('DELETE', 'a-first');
    for (let i = 0; i < 40; i++) await send('DELETE', `build.linux/reg/row-${i}`);
  },

  async '60 updates each second do not make 60 drawings each second'() {
    await put('busy/reg/r-1', { type: 'counter', set: 0 });
    const page = await show('busy');
    await page.evaluate(`(() => {
      window.draws = 0;
      const next = window.requestAnimationFrame;
      window.requestAnimationFrame = (run) => next((time) => { window.draws++; run(time); });
    })()`);
    const seconds = 10;
    const began = Date.now();
    const sent = [];
    for (let i = 1; i <= 60 * seconds; i++) {
      sent.push(put(`busy/reg/r-${i % 20}`, { type: 'counter', set: i, source: `s-${i % 20}` }));
      if (i % 6 === 0) sent.push(log('busy', `Line ${i}`));
      await sleep(Math.max(0, began + (i * 1000) / 60 - Date.now()));
    }
    await Promise.all(sent);
    const draws = await page.evaluate('draws');
    console.log(`    ${sent.length} updates in ${Date.now() - began} ms, ${draws} drawings`);
    assert.ok(draws > 5 * seconds && draws <= 11 * seconds);
    await sameAsNewPage(page, 'busy');
    clean(page);
    await send('DELETE', 'busy');
  },

  async 'the data stays after a server restart, without a writer (T7)'() {
    const address = base.slice('http://'.length);
    await stopServer();
    await startServer(address, 'stays.db');
    await fill();
    const page = await show('build.linux');
    const drawn = async () => [await page.evaluate(text('Registers')), await page.evaluate(text('Log')), await page.evaluate(text('Strip'))];
    await until('the last line shows', async () => (await drawn())[1].includes('failed with code 2'));
    const before = await drawn();
    await stopServer();
    await until('the page is not live', () => page.evaluate(`!document.getElementById('Connection').hidden`));
    await startServer(address, 'stays.db');
    await until('the page is live', () => page.evaluate(live));
    assert.deepEqual(await drawn(), before);
    await log('build.linux', 'After the restart');
    await until('a new line shows', async () => (await drawn())[1].includes('After the restart'));
    // The other tests start from here.
    await stopServer();
    await startServer(address);
    await fill();
  },

  async 'after a server restart the page shows the same as a new page (T8)'() {
    const page = await show('build.linux');
    await page.evaluate(`window.kept = document.querySelector('#Registers .cell')`);
    await stopServer();
    await until('the page shows that it is not connected', () => page.evaluate(`!document.getElementById('Connection').hidden`), 1000);
    await sleep(1200);
    assert.match(await page.evaluate(text('Connection')), /^Not connected since \d\d:\d\d:\d\d/);
    assert.equal(await page.evaluate(`document.title`), 'Stiggle (not live)');
    assert.equal(await page.evaluate(`getComputedStyle(document.getElementById('Registers')).opacity`), '0.55');
    assert.match(await page.evaluate(text('Registers')), /files/);
    if (shots) writeFileSync(path.join(shots, 'not-connected.png'), await page.screenshot());
    await startServer(base.slice('http://'.length));
    await fill();
    await log('build.linux', 'After the restart');
    await until('the page connects again', () => page.evaluate(live));
    await sameAsNewPage(page, 'build.linux');
    assert.equal(await page.evaluate('kept.isConnected'), true);
    assert.equal(page.loads, 1);
    // The browser itself reports each request to a server that is stopped.
    page.problems = page.problems.filter((text) => !/ERR_CONNECTION_REFUSED|ERR_INCOMPLETE_CHUNKED/.test(text));
    clean(page);
  },

  async 'a page that was hidden shows the newest values when the user looks at it'() {
    const page = await show('build.linux');
    // Chrome gives a hidden page no frame, and all that waited when it is visible.
    await page.evaluate(`{
      const real = window.requestAnimationFrame;
      const held = [];
      window.requestAnimationFrame = (step) => held.push(step);
      window.release = () => { window.requestAnimationFrame = real; held.forEach((step) => real(step)); return held.length; };
    }`);
    await stopServer();
    await sleep(300);
    await startServer(base.slice('http://'.length));
    await fill();
    await put('build.linux/reg/files', { type: 'progress', value: 99, total: 200 });
    await sleep(2500);
    assert.doesNotMatch(await page.evaluate(text('Registers')), /99 \/ 200/);
    assert.equal(await page.evaluate('release()'), 1, 'one drawing waits, not one for each change');
    await until('the newest value shows', async () => (await page.evaluate(text('Registers'))).includes('99 / 200'), 1000);
    assert.equal(await page.evaluate(live), true);
  },

  async 'an open page loads itself again when the program is different'() {
    let version = '1'.repeat(32);
    let failing = true;
    let replaced = null;
    const rewrite = ({ url, method, body, headers }) => {
      if (url.endsWith('/api/state')) return null;
      const rest = headers.filter(({ name }) => name.toLowerCase() !== 'etag');
      return {
        headers: method === 'HEAD' && failing ? rest : [...rest, { name: 'ETag', value: replaced ?? `W/"${version}"` }],
        body: body.replace(/data-version="\w*"/, `data-version="${version}"`),
      };
    };
    // The first check fails, so only the page itself can tell its version.
    const page = await show('build.linux', { rewrite });
    await sleep(300);
    failing = false;
    version = '2'.repeat(32);
    await stopServer();
    await startServer(base.slice('http://'.length));
    await fill();
    await until('the page loads again', () => page.loads === 2);
    await until('the page shows values', () => page.evaluate(live));
    await sleep(500);
    assert.equal(page.loads, 2);
    // The program goes back to the first version, and the user loads the page.
    // Then the second version comes again.
    version = '1'.repeat(32);
    await page.evaluate('location.reload()');
    await until('the user loads the page', () => page.loads === 3);
    await until('the page shows values', () => page.evaluate(live));
    await sleep(300);
    version = '2'.repeat(32);
    await stopServer();
    await startServer(base.slice('http://'.length));
    await fill();
    await until('the page loads the second version again', () => page.loads === 4);
    await until('the page shows values', () => page.evaluate(live));
    await sleep(300);
    // A proxy that replaces the tag must not make the page load for ever.
    replaced = '"proxy"';
    await stopServer();
    await startServer(base.slice('http://'.length));
    await fill();
    await until('the page loads one more time', () => page.loads === 5);
    await sleep(1500);
    assert.equal(page.loads, 5);
  },

  async 'the theme changes with the system, and all text is legible (T19)'() {
    const page = await show('build.linux');
    const backgrounds = { dark: '#0a1017', light: '#f4e8c7' };
    for (const theme of ['light', 'dark']) {
      await page.theme(theme);
      await sleep(400);
      const low = await page.evaluate(`(() => {
        const canvas = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
        const rgb = (colour) => { canvas.fillStyle = colour; canvas.fillRect(0, 0, 1, 1); return [...canvas.getImageData(0, 0, 1, 1).data].slice(0, 3); };
        const light = (c) => rgb(c).map((x) => x / 255).map((x) => (x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4))
          .reduce((sum, x, i) => sum + x * [0.2126, 0.7152, 0.0722][i], 0);
        const ratio = (a, b) => { const [x, y] = [light(a), light(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
        const probe = document.createElement('i');
        document.body.append(probe);
        const colour = (name) => { probe.style.color = 'var(--st-' + name + ')'; return getComputedStyle(probe).color; };
        const names = ['text', 'quiet', 'accent', 'running', 'ok', 'warn', 'error', 'blocked', 'idle'];
        const low = names.map((name) => [name, ratio(colour(name), colour('background'))]).filter(([, value]) => value < 4.5);
        low.push(...names.slice(0, 3).map((name) => [name + ' on fill', ratio(colour(name), colour('fill'))]).filter(([, value]) => value < 4.5));
        const want = rgb('${backgrounds[theme]}').join();
        if (rgb(getComputedStyle(document.body).backgroundColor).join() !== want) low.push('background');
        const button = document.querySelector('#Tools wa-button').shadowRoot.querySelector('[part~=base]');
        if (ratio(getComputedStyle(button).color, colour('background')) < 4.5) low.push('button');
        probe.remove();
        return low;
      })()`);
      assert.deepEqual(low, [], theme);
      if (shots) writeFileSync(path.join(shots, `${theme}.png`), await page.screenshot());
    }
    clean(page);
  },

  async 'the division changes its direction and moves correctly'() {
    const page = await show('build.linux');
    const divider = `document.getElementById('Split').shadowRoot.querySelector('[part~=divider]').getBoundingClientRect()`;
    await page.evaluate(`document.querySelector('#Tools wa-button').click()`);
    await sleep(400);
    const at = await page.evaluate(`(() => { const box = ${divider}; return { x: box.x + box.width / 2, y: box.y + box.height / 2 }; })()`);
    const mouse = (type, x) => page.call('Input.dispatchMouseEvent', { type, x, y: at.y, button: 'left', buttons: 1, clickCount: 1 });
    await mouse('mousePressed', at.x);
    await mouse('mouseMoved', at.x - 50);
    await mouse('mouseMoved', at.x - 100);
    await mouse('mouseReleased', at.x - 100);
    const now = await page.evaluate(`(() => { const box = ${divider}; return box.x + box.width / 2; })()`);
    assert.ok(Math.abs(now - at.x + 100) < 3, `${at.x} to ${now}`);
    clean(page);
  },
};

async function sameAsNewPage(page, tab) {
  await sleep(500); // The last events of a second arrive.
  const fresh = await show(tab);
  await sleep(200);
  assert.equal(await page.evaluate(html), await fresh.evaluate(html));
}

function clean(page) {
  assert.deepEqual(page.problems, []);
}

let failed = 0;
await startServer();
const browser = await launch();
try {
  await fill();
  for (const [name, run] of Object.entries(tests)) {
    try {
      await run();
      console.log(`ok   ${name}`);
    } catch (err) {
      failed++;
      console.log(`FAIL ${name}\n${err.stack}`);
      await browser.report();
    }
    // Each page holds one of the 6 connections that a browser permits.
    await browser.closePages();
  }
} finally {
  await browser.close();
  await stopServer();
  rmSync(work, { recursive: true, force: true });
}
process.exitCode = failed > 0 ? 1 : 0;
