// Tests of the log pane and the divided view in a real Chrome (card R3.5):
//
//   node internal/page/test/browser-log.js [directory for screenshots]
//
// It needs the same programs as browser.js.
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { launch, sleep, until } from './chrome.js';

const shots = process.argv[2];
if (shots) mkdirSync(shots, { recursive: true });
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-log-'));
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
  const reply = await fetch(`${base}/api/tabs/${where}`, { method, body: body && JSON.stringify(body) });
  assert.equal(reply.status, 200, `${method} ${where}`);
}
const log = (tab, text, level = 'info', source = 'worker') => send('POST', `${tab}/log`, { text, level, source });
// Each source can write 20 lines each second.
async function many(tab, count, label = 'Line') {
  for (let i = 1; i <= count; i++) await log(tab, `${label} ${i}`, 'info', `w-${label}-${Math.floor((i - 1) / 20)}`);
}
const register = (tab) => send('PUT', `${tab}/reg/files`, { type: 'progress', value: 4, total: 20, source: 'worker' });

const pane = `document.getElementById('Log')`;
const split = `document.getElementById('Split')`;
async function show(tab, options = {}) {
  const page = await browser.open(`${base}/#${tab}`, options);
  await until('the page shows values', () => page.evaluate(`document.querySelectorAll('.cell').length > 0`));
  await sleep(200);
  return page;
}
const gap = (page) => page.evaluate(`${pane}.scrollHeight - ${pane}.scrollTop - ${pane}.clientHeight`);
// The first line that shows, and where its text is in the pane.
const first = (page) => page.evaluate(`(() => {
  const edge = ${pane}.getBoundingClientRect().top;
  const line = [...document.querySelectorAll('.line')].find((one) => one.getBoundingClientRect().bottom > edge);
  return { text: line.querySelector('.text').textContent, top: line.querySelector('.text').getBoundingClientRect().top - edge };
})()`);
const newestButton = (page) => page.evaluate(`(() => { const b = document.querySelector('.newest button'); return b.hidden ? null : b.textContent; })()`);
const scrollTo = async (page, top) => {
  await page.evaluate(`${pane}.scrollTop = ${top}`);
  await sleep(100);
};
const has = (page, text) => until(`the line ${text} shows`, () => page.evaluate(`[...document.querySelectorAll('.line .text')].some((t) => t.textContent === ${JSON.stringify(text)})`));
const same = (a, b) => {
  assert.equal(a.text, b.text);
  assert.ok(Math.abs(a.top - b.top) < 2, `${a.text} moved from ${a.top} to ${b.top}`);
};
const shot = async (page, name) => {
  if (shots) writeFileSync(path.join(shots, `${name}.png`), await page.screenshot());
};
const viewport = (page, width, height) => page.call('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile: false });
const key = async (page, name, code, modifiers = 0) => {
  const event = { key: name, code: name, windowsVirtualKeyCode: code, modifiers };
  await page.call('Input.dispatchKeyEvent', { type: 'rawKeyDown', ...event });
  await page.call('Input.dispatchKeyEvent', { type: 'keyUp', ...event });
  await sleep(150);
};

const tests = {
  async 'the view follows the newest line, or stays where the user reads'() {
    await register('a');
    await many('a', 500);
    const page = await show('a');
    assert.ok(await gap(page) < 2);
    await log('a', 'follows');
    await has(page, 'follows');
    assert.ok(await gap(page) < 2);
    assert.equal(await newestButton(page), null);

    await scrollTo(page, 3000);
    const before = await first(page);
    // A selection in an old line.
    await page.evaluate(`getSelection().selectAllChildren([...document.querySelectorAll('.line .text')].find((t) => t.textContent === ${JSON.stringify(before.text)}))`);
    // Each new line also removes the oldest line at the top.
    await many('a', 40, 'New');
    await has(page, 'New 40');
    same(before, await first(page));
    assert.equal(await page.evaluate('String(getSelection())'), before.text);
    assert.equal(await newestButton(page), '↓ 40 new lines');
    await shot(page, 'scrolled-up-dark');

    // The limit removes the line that the user reads.
    await scrollTo(page, 40);
    await many('a', 30, 'More');
    await has(page, 'More 30');
    assert.equal(await page.evaluate(`${pane}.scrollTop`), 0);
    assert.equal(await newestButton(page), '↓ 70 new lines');

    await page.evaluate(`document.querySelector('.newest button').focus(); document.querySelector('.newest button').click()`);
    await sleep(100);
    assert.ok(await gap(page) < 2);
    assert.equal(await newestButton(page), null);
    assert.equal(await page.evaluate('document.activeElement.id'), 'Log');

    // The keyboard scrolls the pane, and the end follows again.
    await key(page, 'PageUp', 33);
    await sleep(400);
    assert.ok(await gap(page) > 50);
    await key(page, 'End', 35);
    await sleep(400);
    await log('a', 'follows again');
    await has(page, 'follows again');
    await sleep(150);
    assert.ok(await gap(page) < 2);
    assert.deepEqual(page.problems, []);
  },

  async 'each tab keeps its place; an empty and a removed log are correct'() {
    await register('b');
    await many('b', 100);
    await register('empty');
    const page = await show('a');
    const open = async (tab) => {
      await page.evaluate(`location.hash = '#${tab}'`);
      await sleep(300);
    };
    await scrollTo(page, 2000);
    const before = await first(page);
    await open('b');
    assert.ok(await gap(page) < 2, 'a new tab follows');
    await open('empty');
    assert.equal(await page.evaluate(`document.querySelectorAll('.line').length`), 0);
    assert.equal(await newestButton(page), null);
    await shot(page, 'empty-log');
    await many('a', 5, 'Away');
    await open('a');
    same(before, await first(page));
    assert.equal(await newestButton(page), '↓ 5 new lines');

    await send('DELETE', 'a/log');
    await sleep(300);
    assert.equal(await page.evaluate(`document.querySelectorAll('.line').length`), 0);
    assert.equal(await newestButton(page), null);
    await many('a', 80, 'After');
    await has(page, 'After 80');
    await sleep(150);
    assert.ok(await gap(page) < 2);
    assert.deepEqual(page.problems, []);
  },

  async 'long text is never wider than the pane, and the date shows where it changes'() {
    await register('long');
    await log('long', 'Yesterday, before midnight');
    await log('long', 'The first line of today');
    await log('long', 'x'.repeat(2000), 'warn');
    await log('long', 'First line\nsecond line\n    indented\tline', 'error');
    await log('long', 'A long sentence with many words that must wrap in the pane, then a path: ' + '/segment'.repeat(30), 'info', 'a-source-with-a-very-long-name-0123456789-0123456789');
    await log('long', '<b>not bold</b>');
    const yesterday = new Date(Date.now() - 86_400_000).toISOString();
    const rewrite = ({ url, body }) => {
      if (!url.endsWith('/api/state')) return null;
      const state = JSON.parse(body);
      state.tabs.find((tab) => tab.name === 'long').log[0].time = yesterday;
      return { body: JSON.stringify(state) };
    };
    const page = await show('long', { rewrite });
    assert.equal(await page.evaluate(`document.querySelectorAll('.line[data-day]').length`), 2);
    for (const [name, width, height] of [['wide', 1100, 760], ['narrow', 360, 700]]) {
      await viewport(page, width, height);
      for (const theme of ['dark', 'light']) {
        await page.theme(theme);
        await sleep(300);
        assert.ok(await page.evaluate(`${pane}.scrollWidth <= ${pane}.clientWidth && document.documentElement.scrollWidth <= innerWidth`), `${name} is too wide`);
        await shot(page, `long-bottom-${name}-${theme}`);
        await scrollTo(page, 0);
        await shot(page, `long-top-${name}-${theme}`);
        await scrollTo(page, 1e6);
      }
    }
    assert.deepEqual(page.problems, []);
  },

  async 'the division: direction, position, limits, keys and reload'() {
    await register('c');
    await many('c', 200);
    await log('c', 'The disk is 91% full', 'warn');
    await log('c', 'The upload failed with code 2', 'error');
    await many('c', 6, 'Tail');
    const page = await show('c');
    await page.evaluate(`localStorage.clear()`);
    const state = () => page.evaluate(`[${split}.orientation, Math.round(${split}.position)]`);
    const sizes = () => page.evaluate(`['Registers', 'Log'].map((id) => { const r = document.getElementById(id).getBoundingClientRect(); return [r.width, r.height]; })`);
    const click = async () => {
      await page.evaluate(`document.querySelector('#Tools wa-button').click()`);
      await sleep(400);
    };
    const reload = async () => {
      const loads = page.loads;
      await page.call('Page.reload');
      await until('the page loads again', () => page.loads > loads);
      await until('the page shows lines', () => page.evaluate(`document.querySelectorAll('.line').length > 0`));
      await sleep(400);
    };
    assert.deepEqual(await state(), ['vertical', 69]);
    await shot(page, 'stacked-dark');

    // The place of the log survives a change of direction and back.
    await scrollTo(page, 1500);
    const before = await first(page);
    await click();
    assert.deepEqual(await state(), ['horizontal', 60]);
    assert.equal((await first(page)).text, before.text);
    await shot(page, 'beside-dark');
    await page.theme('light');
    await sleep(300);
    await shot(page, 'beside-light');
    await click();
    same(before, await first(page));
    await shot(page, 'stacked-light');
    await page.theme('dark');
    // A view at the end stays at the end.
    await scrollTo(page, 1e6);
    await click();
    assert.ok(await gap(page) < 2);

    // Keys move the divider, and no pane disappears.
    await page.evaluate(`${split}.shadowRoot.querySelector('[part~=divider]').focus()`);
    await key(page, 'ArrowLeft', 37, 8);
    assert.deepEqual(await state(), ['horizontal', 50]);
    await shot(page, 'divider-focus');
    await key(page, 'Home', 36);
    assert.deepEqual(await state(), ['horizontal', 10]);
    assert.ok((await sizes())[0][0] > 90);
    await key(page, 'ArrowRight', 39);
    assert.deepEqual(await state(), ['horizontal', 11]);
    await key(page, 'End', 35);
    assert.deepEqual(await state(), ['horizontal', 90]);
    assert.ok((await sizes())[1][0] > 90);
    // The thin pane is still readable.
    assert.ok(await page.evaluate(`[...document.querySelectorAll('.line')].at(-1).getBoundingClientRect().height < 100`));
    await shot(page, 'log-at-least');
    assert.ok(await gap(page) < 2);
    await key(page, 'ArrowLeft', 37, 8);
    await reload();
    assert.deepEqual(await state(), ['horizontal', 80]);
    assert.ok(await gap(page) < 2);

    // A drag after a reload moves the divider with the pointer.
    const at = await page.evaluate(`(() => { const b = ${split}.shadowRoot.querySelector('[part~=divider]').getBoundingClientRect(); return { x: b.x + 2, y: b.y + 100 }; })()`);
    const mouse = (type, x) => page.call('Input.dispatchMouseEvent', { type, x, y: at.y, button: 'left', buttons: 1, clickCount: 1 });
    await mouse('mousePressed', at.x);
    await mouse('mouseMoved', at.x - 220);
    await mouse('mouseReleased', at.x - 220);
    await sleep(200);
    assert.deepEqual(await state(), ['horizontal', 60]);

    // A narrow screen: one above the other, and the choice of the user stays.
    await viewport(page, 390, 780);
    await sleep(400);
    assert.deepEqual(await state(), ['vertical', 69]);
    assert.equal(await page.evaluate(`document.querySelector('#Tools wa-button').hidden`), true);
    const [registers, lines] = await sizes();
    assert.ok(registers[0] === 390 && lines[0] === 390 && lines[1] > 100);
    await shot(page, 'phone-dark');
    await page.theme('light');
    await sleep(300);
    await shot(page, 'phone-light');
    await page.theme('dark');
    await viewport(page, 1100, 760);
    await sleep(400);
    assert.deepEqual(await state(), ['horizontal', 60]);

    // Rubbish in the storage, and a storage that fails.
    for (const rubbish of ['{', 'null', '7', '{"direction":"__proto__","stacked":"9","beside":null}', '{"direction":"constructor","stacked":1e999}']) {
      await page.evaluate(`localStorage.setItem('stiggle.split', ${JSON.stringify(rubbish)})`);
      await reload();
      assert.deepEqual(await state(), ['vertical', 69], rubbish);
    }
    await page.evaluate(`localStorage.setItem('stiggle.split', '{"direction":"beside","beside":400}')`);
    await reload();
    assert.deepEqual(await state(), ['horizontal', 90]);
    await page.call('Page.addScriptToEvaluateOnNewDocument', {
      source: `Object.defineProperty(window, 'localStorage', { get() { throw new Error('no storage'); } });`,
    });
    await reload();
    assert.deepEqual(await state(), ['vertical', 69]);
    await click();
    assert.deepEqual(await state(), ['horizontal', 60]);
    assert.deepEqual(page.problems, []);
  },

  async 'no tabs at the start, and a server restart'() {
    await stopServer();
    await startServer(base.slice('http://'.length));
    const page = await browser.open(`${base}/`);
    await page.evaluate(`localStorage.clear()`);
    await page.call('Page.reload');
    await until('the page loads again', () => page.loads === 2);
    await until('there are no tabs', () => page.evaluate(`!document.getElementById('Empty').hidden`));
    // The division changes while it is hidden.
    await page.evaluate(`document.querySelector('#Tools wa-button').click()`);
    await sleep(300);
    await register('d');
    await many('d', 100);
    await has(page, 'Line 100');
    await sleep(300);
    assert.deepEqual(await page.evaluate(`[${split}.orientation, ${split}.position]`), ['horizontal', 60]);
    assert.ok(await gap(page) < 2);
    await scrollTo(page, 200);

    // The numbers of the lines start again.
    await stopServer();
    await startServer(base.slice('http://'.length));
    await register('d');
    await many('d', 60, 'Restarted');
    await has(page, 'Restarted 60');
    await sleep(300);
    assert.equal(await page.evaluate(`document.querySelectorAll('.line').length`), 60);
    assert.ok(await gap(page) < 2);
    assert.equal(await newestButton(page), null);
    page.problems = page.problems.filter((text) => !/ERR_CONNECTION_REFUSED|ERR_INCOMPLETE_CHUNKED/.test(text));
    assert.deepEqual(page.problems, []);
  },

  async '500 lines and 20 new lines each second stay smooth'() {
    await register('busy');
    await many('busy', 500);
    const page = await show('busy');
    for (const [place, top] of [['following', 1e6], ['reading', 3000]]) {
      await scrollTo(page, top);
      await page.evaluate(`(() => {
        window.slow = []; window.drawTimes = [];
        new PerformanceObserver((list) => slow.push(...list.getEntries().map((e) => e.duration))).observe({ type: 'longtask' });
        window.original ??= window.requestAnimationFrame.bind(window);
        const next = window.original;
        window.requestAnimationFrame = (run) => next((time) => {
          const began = performance.now(); run(time); document.body.offsetHeight; drawTimes.push(performance.now() - began);
        });
      })()`);
      const before = await first(page);
      const began = Date.now();
      for (let i = 1; i <= 100; i++) {
        await log('busy', `${place} ${i}`, 'info', `fast-${place}`);
        await sleep(Math.max(0, began + i * 50 - Date.now()));
      }
      await has(page, `${place} 100`);
      const [slow, draws] = await page.evaluate(`[slow, drawTimes]`);
      draws.sort((a, b) => a - b);
      const at = (part) => draws[Math.floor((draws.length - 1) * part)];
      console.log(`    ${place}: ${draws.length} drawings, median ${at(0.5).toFixed(1)} ms, 95% ${at(0.95).toFixed(1)} ms, longest ${at(1).toFixed(1)} ms, ${slow.length} long tasks`);
      // One slow drawing can come from a busy computer.
      assert.ok(at(0.95) < 16, `95% of the drawings take up to ${at(0.95)} ms`);
      if (place === 'reading') same(before, await first(page));
      else assert.ok(await gap(page) < 2);
    }
    assert.deepEqual(page.problems, []);
  },
};

let failed = 0;
await startServer();
const browser = await launch();
try {
  for (const [name, run] of Object.entries(tests)) {
    try {
      await run();
      console.log(`ok   ${name}`);
    } catch (err) {
      failed++;
      console.log(`FAIL ${name}\n${err.stack}`);
      await browser.report();
    }
    await browser.closePages();
  }
} finally {
  await browser.close();
  await stopServer();
  rmSync(work, { recursive: true, force: true });
}
process.exitCode = failed > 0 ? 1 : 0;
