// Tests of the register pane in a real Chrome, with a real server that has its
// own port. Refer to browser.js, which has the tests of the full page:
//
//   node internal/page/test/browser-widgets.js [directory for screenshots]
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { launch, sleep, until } from './chrome.js';

const shots = process.argv[2];
if (shots) mkdirSync(shots, { recursive: true });
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-widgets-'));
const program = path.join(work, process.platform === 'win32' ? 'stiggle.exe' : 'stiggle');
execFileSync('go', ['build', '-o', program, '.'], { cwd: path.join(import.meta.dirname, '../../..'), stdio: 'inherit' });
const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !name.startsWith('STIGGLE_')));

let server;
let base;
// Usually each start has a new database, so the server has no data.
let starts = 0;
async function startServer(address = '127.0.0.1:0', db = `${++starts}.db`) {
  server = spawn(program, ['serve', '--addr', address, '--db', db], { cwd: work, env, stdio: ['ignore', 'pipe', 'inherit'] });
  const [text] = await once(server.stdout, 'data');
  base = String(text).match(/http:\/\/[\d.]+:\d+/)[0];
}
async function stopServer() {
  const ended = once(server, 'exit');
  server.kill();
  await ended;
}
async function put(where, body) {
  const [tab, name] = where.split('/');
  const reply = await fetch(`${base}/api/tabs/${tab}/reg/${name}`, { method: 'PUT', body: JSON.stringify({ source: 'worker', ...body }) });
  assert.equal(reply.status, 200, await reply.clone().text());
}

// The server sets all times, so the samples of a long job are put into its
// reply on the way to the page. samples makes them: one each interval, the
// last one some seconds ago.
const samples = (count, interval, size, last, ago = 0) => (now) => Array.from({ length: count }, (_, i) =>
  [new Date(now - (ago + (count - 1 - i) * interval) * 1000).toISOString(), last - (count - 1 - i) * size]);
const register = (name, type, value, more = {}) => ({ name, type, value, source: 'worker', samples: [], ...more });
const progress = (name, value, total, more) => register(name, 'progress', { value, total }, more);
const counter = (name, value, more) => register(name, 'counter', { value }, more);
const status = (name, state, text = '', more) => register(name, 'status', { state, text }, { source: 'planner', ...more });
const note = (name, value, more) => register(name, 'text', { value }, more);

function withTabs(tabs, ended = []) {
  return ({ url, body }) => {
    if (!url.endsWith('/api/state')) return null;
    const state = JSON.parse(body);
    const now = Date.parse(state.server_time);
    state.tabs = Object.entries(tabs).map(([name, registers]) => ({
      name,
      log: [{ id: 1, time: state.server_time, source: 'worker', level: 'info', text: 'An example' }],
      sources: ['planner', 'worker'].map((source) => ({ name: source, last_seen: state.server_time, ended: ended.includes(source) })),
      registers: registers.map((one, i) => ({
        size: null, order: i + 1, updated: state.server_time, ...one,
        samples: typeof one.samples === 'function' ? one.samples(now) : one.samples,
      })),
    }));
    return { body: JSON.stringify(state) };
  };
}

const typical = [
  progress('files', 84, 200, { samples: samples(60, 1, 0.9, 84) }),
  status('upload', 'running', 'Part 3 of 8'),
  counter('errors', 3),
];
const twelve = [
  ...typical,
  status('schema', 'blocked', 'Do you want to keep the old column in the table?'),
  progress('download', 734_003_200, 2_147_483_648, { samples: samples(60, 1, 5_300_000, 734_003_200) }),
  note('branch', 'feature/example'),
  status('tests', 'error', '3 of 412 tests failed'),
  status('lint', 'ok'),
  progress('pages', 120, 120),
  status('disk', 'warn', '91% full'),
  status('deploy', 'idle', 'After the tests'),
  counter('rows', 1_284_930),
];
const states = ['ok', 'running', 'ok', 'idle', 'ok', 'warn', 'running', 'ok'];
const full = [
  ...twelve,
  ...Array.from({ length: 8 }, (_, i) => status(`step-${i + 1}`, states[i], `An example of step ${i + 1}`)),
  ...Array.from({ length: 6 }, (_, i) => progress(`shard-${i + 1}`, 13 * i + 5, 80, { samples: samples(4, 90 / (i + 1), 1, 13 * i + 5) })),
  counter('retries', 0), counter('balance', -1520.75), counter('queue', 48),
  note('model', 'example-large'), note('last-file', 'reports/2026/december/summary-of-the-month.csv'),
  status('review', 'blocked', 'Approve the plan'),
];
const word = 'x'.repeat(500);
const name64 = `${'long-'.repeat(12)}name`;
const sentence = 'The quick brown fox jumps over the lazy dog. '.repeat(12).slice(0, 500);
const extreme = [
  progress(name64, 1, 1000, { source: name64 }),
  progress('total-of-0', 0, 0),
  progress('almost', 199.9, 200),
  progress('large', 9_007_199_254_740_000, 9_007_199_254_740_991),
  counter(name64, Number.MAX_SAFE_INTEGER, { source: name64 }),
  counter('sum', 0.1 + 0.2),
  counter('negative', -1_234_567.891),
  counter('huge', -1.7976931348623157e308),
  status('long-text', 'blocked', sentence, { source: name64 }),
  status('one-word', 'error', word),
  note('text', sentence), note('word', word), note('lines', 'one\ntwo\nthree\nfour\nfive'), note('empty', ''),
  note('wide', '\u6f22\u5b57'.repeat(16)),
  register('new-type', 'timer', { running: true, elapsed_ms: 10 }),
  register('new-state', 'status', { state: 'paused', text: 'A newer server' }),
  register('proto', 'status', { state: '__proto__', text: '' }),
  register('no-value', 'progress', null), register('no-field', 'counter'), register('wrong', 'progress', { value: 'x', total: [] }),
  counter('after', 42),
];

const ready = `document.getElementById('Connection').hidden && document.querySelectorAll('.cell').length > 0`;
async function show(tab, { size = [1280, 720], ...options } = {}) {
  const page = await browser.open(`${base}/#${tab}`, options);
  await resize(page, ...size);
  await until('the page shows values', () => page.evaluate(ready));
  await sleep(200); // The icons.
  page.cell = (name, more = '') => page.evaluate(`[...document.querySelectorAll('.cell')]
    .find((cell) => cell.querySelector('.name').textContent === ${JSON.stringify(name)})${more || '.innerText.split(/\\n+/)'}`);
  return page;
}
async function resize(page, width, height) {
  await page.call('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile: false });
  await sleep(100);
}
async function shoot(page, name) {
  if (shots) writeFileSync(path.join(shots, `${name}.png`), await page.screenshot());
}
const key = async (page, name) => {
  for (const type of ['keyDown', 'keyUp']) await page.call('Input.dispatchKeyEvent', { type, key: name, code: name, windowsVirtualKeyCode: { Tab: 9, Escape: 27 }[name] });
};
const clean = (page) => assert.deepEqual(page.problems, []);

const tests = {
  async 'all kinds show their value'() {
    const page = await show('m', { rewrite: withTabs({ m: [...twelve, ...extreme] }) });
    assert.deepEqual(await page.cell('files'), ['files', 'worker', '42%', '2 min 10 s left', '84 / 200', '54/min']);
    assert.deepEqual(await page.cell('pages'), ['pages', 'worker', '100%', '120 / 120']);
    assert.deepEqual(await page.cell('total-of-0'), ['total-of-0', 'worker', '0 / 0', 'nothing to do']);
    assert.deepEqual(await page.cell('almost'), ['almost', 'worker', '99%', '199.9 / 200']);
    assert.deepEqual(await page.cell('sum'), ['sum', 'worker', '0.3']);
    assert.deepEqual(await page.cell('schema'), ['schema', 'planner', 'blocked', 'Do you want to keep the old column in the table?']);
    assert.deepEqual(await page.cell('new-type'), ['new-type', 'worker', '{"running":true,"elapsed_ms":10}']);
    assert.deepEqual(await page.cell('new-state'), ['new-state', 'worker', 'paused', 'A newer server']);
    assert.deepEqual(await page.cell('proto'), ['proto', 'worker', '__proto__']);
    assert.deepEqual(await page.cell('no-value'), ['no-value', 'worker', 'null']);
    assert.deepEqual(await page.cell('after'), ['after', 'worker', '42']);
    const icons = await page.evaluate(`[...document.querySelectorAll('.status')].slice(0, 6)
      .map((cell) => [cell.dataset.state, cell.querySelector('wa-icon').name, !!cell.querySelector('wa-icon').shadowRoot.querySelector('path')].join())`);
    assert.deepEqual(icons, ['running,play,true', 'blocked,hand,true', 'error,circle-xmark,true', 'ok,check,true', 'warn,triangle-exclamation,true', 'idle,pause,true']);
    assert.equal(await page.cell('files', `.querySelector('wa-progress-bar').shadowRoot.querySelector('.indicator').getBoundingClientRect().width.toFixed()`),
      await page.cell('files', `.querySelector('wa-progress-bar').getBoundingClientRect().width`).then((width) => (width * 0.42).toFixed()));
    clean(page);
  },

  async '32 un-sized registers use two scrollable panes of small cells'() {
    const page = await show('m', { rewrite: withTabs({ m: full }) });
    for (const size of [[1280, 720], [1440, 800], [1920, 950]]) {
      await resize(page, ...size);
      const [inside, pane, sizes, cells] = await page.evaluate(`(() => {
        const pane = document.getElementById('Registers');
        const boxes = [...pane.querySelectorAll('.cell')].map((cell) => cell.getBoundingClientRect());
        return [Math.ceil(pane.firstChild.getBoundingClientRect().height), pane.clientHeight, new Set(boxes.map((box) => box.width.toFixed() + 'x' + box.height.toFixed())).size, boxes.length];
      })()`);
      console.log(`    ${size.join(' x ')}: ${inside} of ${pane} pixels`);
      assert.ok(inside >= pane * 2 && inside >= 960, `${size}: ${inside} pixels in a viewport of ${pane}`);
      assert.deepEqual([sizes, cells], [1, 32]);
    }
    clean(page);
  },

  async 'long text stays in its cell, and all of it can be reached with the keyboard'() {
    const page = await show('m', { rewrite: withTabs({ m: extreme }) });
    for (const width of [320, 700, 1280]) {
      await resize(page, width, 720);
      await sleep(1100); // The next drawing measures again.
      const wrong = await page.evaluate(`(() => {
        const pane = document.getElementById('Registers');
        const wrong = [];
        for (const cell of pane.querySelectorAll('.cell')) {
          const box = cell.getBoundingClientRect();
          for (const part of cell.querySelectorAll('*')) {
            const inner = part.getBoundingClientRect();
            if (inner.width > 0 && (inner.right > box.right + 0.5 || inner.left < box.left - 0.5 || inner.bottom > box.bottom + 0.5)) wrong.push(cell.innerText.slice(0, 20) + ' ' + part.className);
          }
        }
        return wrong;
      })()`);
      assert.deepEqual(wrong, [], `width ${width}`);
    }
    const cut = await page.evaluate(`[...document.querySelectorAll('.cell[tabindex]')].map((cell) => cell.querySelector('.name').textContent)`);
    assert.equal(cut.filter((name) => name === name64).length, 2);
    for (const name of ['sum', 'after']) assert.ok(!cut.includes(name), `${name} is not cut`);
    for (const name of ['long-text', 'one-word', 'text', 'word']) assert.ok(cut.includes(name), name);
    await page.evaluate(`document.querySelector('.cell[tabindex]').focus()`);
    // The remove buttons are between the cells.
    const nextCell = async () => {
      do await key(page, 'Tab'); while (await page.evaluate(`document.activeElement.className === 'remove'`));
    };
    for (const name of cut) {
      const [focused, hidden, visible] = await page.evaluate(`(() => {
        const cell = document.activeElement;
        const box = cell.firstChild.getBoundingClientRect();
        const pane = document.getElementById('Registers').getBoundingClientRect();
        const parts = [...cell.querySelectorAll('.name, .source, .value, .note')];
        const hidden = parts.filter((part) => { const inner = part.getBoundingClientRect(); return part.scrollWidth > part.clientWidth + 1 || inner.right > box.right || inner.bottom > box.bottom; });
        return [cell.querySelector('.name').textContent, hidden.map((part) => part.className), box.top >= pane.top - 1 && box.bottom <= pane.bottom + 1];
      })()`);
      assert.deepEqual([focused, hidden, visible], [name, [], true]);
      if (name === 'text') await shoot(page, 'open-cell-dark');
      await nextCell();
    }
    await page.evaluate(`document.querySelector('.cell[tabindex]').focus()`);
    await sleep(1200);
    assert.equal(await page.evaluate(`document.activeElement.className`), 'cell progress', 'an update must not close it');
    await key(page, 'Escape');
    assert.equal(await page.evaluate(`document.activeElement === document.body`), true);
    await page.cell('word', '.scrollIntoView()');
    const at = await page.cell('word', '.getBoundingClientRect().toJSON()');
    for (const type of ['mousePressed', 'mouseReleased']) {
      await page.call('Input.dispatchMouseEvent', { type, x: at.x + 20, y: at.y + 40, button: 'left', clickCount: 1 });
    }
    assert.equal(await page.evaluate(`document.activeElement.querySelector('.name')?.textContent`), 'word', 'a click opens a cell too');
    clean(page);
  },

  async 'the rate and the estimate appear only if they are known'() {
    const moving = { samples: samples(20, 2, 1, 50) };
    const m = [
      progress('moving', 50, 100, moving),
      progress('silent', 50, 100, { samples: samples(20, 2, 1, 50, 300) }),
      progress('one', 50, 100, { samples: samples(1, 1, 1, 50) }),
      progress('completed', 100, 100, { samples: samples(20, 2, 1, 100) }),
      progress('ended', 50, 100, { ...moving, source: 'planner' }),
      progress('soon-silent', 50, 100, { samples: samples(20, 2, 1, 50, 7) }),
    ];
    const page = await show('m', { rewrite: withTabs({ m }, ['planner']) });
    assert.deepEqual((await page.cell('moving')).slice(3), ['1 min 40 s left', '50 / 100', '30/min']);
    assert.equal((await page.cell('soon-silent')).length, 6);
    for (const name of ['silent', 'one', 'completed', 'ended']) assert.equal((await page.cell(name)).length, 4, name);
    await until('the rate goes away', async () => (await page.cell('soon-silent')).length === 4);
    assert.equal((await page.cell('moving')).length, 6);
    await stopServer();
    await until('a page that is not live shows no rate', async () => (await page.cell('moving')).length === 4, 2000);
    await startServer(base.slice('http://'.length));
  },

  async 'a real job shows its rate, keeps its cell and looks the same on a new page'() {
    await put('job/files', { type: 'progress', value: 0, total: 40 });
    await put('job/state', { type: 'status', state: 'running' });
    const page = await show('job');
    await page.evaluate(`window.kept = [...document.querySelectorAll('.cell, .cell *')]; 0`);
    for (let i = 1; i <= 12; i++) {
      await sleep(500);
      await put('job/files', { type: 'progress', value: i, total: 40 });
    }
    await put('job/state', { type: 'status', state: 'blocked', text: 'Approve' });
    await sleep(400);
    const cell = await page.cell('files');
    console.log(`    ${cell.join(', ')}`);
    assert.match(cell.join(), /^files,worker,30%,1\d s left,12 \/ 40,(1\.\d\/s|2\.0\/s)$/);
    assert.deepEqual(await page.cell('state'), ['state', 'worker', 'blocked', 'Approve']);
    assert.equal(await page.evaluate(`kept.every((part) => part.isConnected)`), true);
    const stable = `document.getElementById('Registers').innerHTML.replace(/\\d+ s left/, '')`; // The time goes on.
    const fresh = await show('job');
    assert.equal(await page.evaluate(stable), await fresh.evaluate(stable));
    assert.equal(await page.cell('files', `.querySelector('wa-progress-bar').shadowRoot.getAnimations().length`), 0);
    clean(page);
  },

  async 'a bar does not move from the value of one tab to the value of the next'() {
    const page = await show('a', { rewrite: withTabs({ a: [progress('files', 10, 100)], b: [progress('files', 90, 100)] }) });
    const widths = await page.evaluate(`(async () => {
      const widths = new Set();
      location.hash = '#b';
      const end = performance.now() + 600;
      while (performance.now() < end) {
        await new Promise(requestAnimationFrame);
        const bar = document.querySelector('wa-progress-bar');
        const part = bar.shadowRoot?.querySelector('.indicator');
        if (part) widths.add(Math.round((part.getBoundingClientRect().width / bar.getBoundingClientRect().width) * 100));
      }
      return [...widths];
    })()`);
    assert.deepEqual(widths.filter((width) => width !== 0), [10, 90]);
    clean(page);
  },

  async 'a screen reader gets the text, and no message for each update'() {
    const page = await show('m', { rewrite: withTabs({ m: typical }) });
    const { nodes } = await page.call('Accessibility.getFullAXTree');
    const pane = nodes.find(({ name, role }) => role?.value === 'region' && name?.value === 'Registers');
    const byId = new Map(nodes.map((node) => [node.nodeId, node]));
    const roles = new Set();
    const read = (node) => node.childIds.map((id) => byId.get(id)).flatMap((child) => {
      if (!child.ignored) roles.add(child.role.value);
      return child.role?.value === 'StaticText' ? [child.name.value] : read(child);
    });
    assert.deepEqual(read(pane), ['files', 'worker', '42%', '2 min 10 s left', '84 / 200', '54/min',
      'upload', 'planner', 'running', 'Part 3 of 8', 'errors', 'worker', '3']);
    for (const role of ['progressbar', 'image', 'status', 'alert', 'log']) assert.ok(!roles.has(role), role);
    assert.ok(roles.has('list') && roles.has('listitem'), [...roles].join());
    assert.equal(await page.evaluate(`document.querySelectorAll('#Registers [aria-live]').length`), 0);
    clean(page);
  },

  async 'all text in the cells has sufficient contrast, also in an open cell'() {
    const page = await show('m', { rewrite: withTabs({ m: [...full, ...extreme] }) });
    for (const theme of ['dark', 'light']) {
      await page.theme(theme);
      await sleep(400);
      const low = await page.evaluate(`(() => {
        const canvas = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
        const light = (colour) => {
          canvas.fillStyle = colour;
          canvas.fillRect(0, 0, 1, 1);
          return [...canvas.getImageData(0, 0, 1, 1).data].slice(0, 3).map((x) => x / 255)
            .map((x) => (x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4)).reduce((sum, x, i) => sum + x * [0.2126, 0.7152, 0.0722][i], 0);
        };
        const ratio = (a, b) => { const [x, y] = [light(a), light(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
        const back = (part) => { const own = getComputedStyle(part).backgroundColor; return own === 'rgba(0, 0, 0, 0)' ? back(part.parentElement) : own; };
        const low = [];
        const check = (cell) => cell.querySelectorAll('.head > *, .main > *, .foot > *, .value, .note').forEach((part) => {
          const value = ratio(getComputedStyle(part).color, back(part));
          if (value < 4.5) low.push([cell.innerText.slice(0, 20), part.className, value]);
        });
        for (const cell of document.querySelectorAll('.cell')) {
          check(cell);
          if (cell.tabIndex === 0) { cell.focus(); check(cell); cell.blur(); }
        }
        return low;
      })()`);
      assert.deepEqual(low, [], theme);
    }
    clean(page);
  },
};

// The screenshots are for a person. They check nothing.
async function screenshots() {
  const tabs = { three: typical, twelve, full, extreme };
  const page = await show('three', { rewrite: withTabs(tabs) });
  for (const theme of ['dark', 'light']) {
    await page.theme(theme);
    for (const [name, size] of [['wide', [1440, 800]], ['narrow', [420, 800]]]) {
      await resize(page, ...size);
      for (const tab of Object.keys(tabs)) {
        await page.evaluate(`location.hash = '#${tab}'`);
        await sleep(400);
        await shoot(page, `${tab}-${name}-${theme}`);
      }
    }
  }
}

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
  if (shots) await screenshots();
} finally {
  await browser.close();
  await stopServer();
  rmSync(work, { recursive: true, force: true });
}
process.exitCode = failed > 0 ? 1 : 0;
