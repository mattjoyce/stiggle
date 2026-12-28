// Tests of stale registers in a real Chrome, with a real server that has its
// own port and a short stale time. Refer to browser.js, which has the tests of
// the full page:
//
//   node internal/page/test/browser-stale.js [directory for screenshots]
import assert from 'node:assert/strict';
import { execFile, execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { promisify } from 'node:util';
import { launch, sleep, until } from './chrome.js';

const STALE = 2000; // ms
const LATE = 5000; // The page draws each second, but a busy computer is slow.

const shots = process.argv[2];
if (shots) mkdirSync(shots, { recursive: true });
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-stale-'));
const program = path.join(work, process.platform === 'win32' ? 'stiggle.exe' : 'stiggle');
execFileSync('go', ['build', '-o', program, '.'], { cwd: path.join(import.meta.dirname, '../../..'), stdio: 'inherit' });
const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !name.startsWith('STIGGLE_')));

let server;
let base;
async function startServer(address = '127.0.0.1:0') {
  server = spawn(program, ['serve', '--addr', address, '--db', 'stale.db', '--stale', `${STALE}ms`], { cwd: work, env, stdio: ['ignore', 'pipe', 'inherit'] });
  const [text] = await once(server.stdout, 'data');
  base = String(text).match(/http:\/\/[\d.]+:\d+/)[0];
}
async function stopServer() {
  const ended = once(server, 'exit');
  server.kill();
  await ended;
}
async function send(method, where, body) {
  const reply = await fetch(`${base}/api/tabs/${where}`, { method, body: JSON.stringify(body) });
  assert.equal(reply.status, 200, await reply.clone().text());
}
const count = (tab, name, source, set = 1) => send('PUT', `${tab}/reg/${name}`, { type: 'counter', set, source });
const state = (tab, name, source, value) => send('PUT', `${tab}/reg/${name}`, { type: 'status', state: value, source });
const end = (tab, source) => promisify(execFile)(program, ['end', '--tab', tab, '--source', source], { cwd: work, env: { ...env, STIGGLE_URL: base } });

async function show(tab, options) {
  const page = await browser.open(`${base}/#${tab}`, options);
  await until('the page shows values', () => page.evaluate(
    `document.getElementById('Connection').hidden && document.querySelectorAll('.cell').length > 0`));
  // The names of the stale registers, and all that shows an age.
  page.stale = async () => {
    const [marked, aged] = await page.evaluate(`['.stale .name', '.cell:has(.age) .name']
      .map((parts) => [...document.querySelectorAll('#Registers ' + parts)].map((part) => part.textContent))`);
    assert.deepEqual(marked, aged, 'a mark and an age are always together');
    return marked;
  };
  page.become = (names, limit = STALE + LATE) => until(`stale: ${names}`, async () => (await page.stale()).join() === names.join(), limit);
  return page;
}
// never fails if one of the names is stale at some time before the end.
async function never(page, names, time) {
  for (const last = Date.now() + time; Date.now() < last; await sleep(50)) {
    const now = await page.stale();
    assert.deepEqual(now.filter((name) => names.includes(name)), []);
  }
}
const clean = (page) => assert.deepEqual(page.problems, []);

// These only wait, each in its own tab, so they run at the same time.
const together = {
  async 'a silent source gets the stale mark and an age, and loses them with an update (T22)'() {
    const fill = async () => {
      for (const one of [['one', 'quiet'], ['two', 'quiet'], ['old', 'busy']]) await count('t22', ...one);
    };
    await fill();
    const page = await show('t22');
    await fill(); // The start of the page can take longer than the stale time.
    await page.become([], 1000);
    // "busy" sends only a different register. Its silent one stays fresh.
    const beat = setInterval(() => count('t22', 'new', 'busy').catch(() => {}), 300);
    await page.become(['one', 'two']);
    assert.match(await page.evaluate(`document.querySelector('.stale').innerText`), /^one\s+quiet\s+5 s ago\s+1$/);
    await until('the age increases', () => page.evaluate(`document.querySelector('.stale .age')?.textContent === '10 s ago'`), 9000);
    assert.deepEqual(await page.stale(), ['one', 'two']);
    clearInterval(beat);
    await count('t22', 'one', 'quiet', 2);
    await until('all of the source is fresh', async () => !(await page.stale()).some((name) => ['one', 'two'].includes(name)), 1000);
    clean(page);
  },

  async 'a source with a status in state blocked is not stale (T23)'() {
    await count('t23', 'files', 'asks');
    await state('t23', 'state', 'asks', 'blocked');
    await count('t23', 'other', 'quiet');
    const page = await show('t23');
    await page.become(['other']);
    await never(page, ['files', 'state'], STALE);
    await state('t23', 'state', 'asks', 'running');
    await never(page, ['files', 'state'], STALE / 2);
    await page.become(['files', 'state', 'other']);
    clean(page);
  },

  async 'a source that ended is not stale, and can be again after an update (T24, T26)'() {
    await count('t24', 'files', 'done');
    await count('t24', 'other', 'quiet');
    const page = await show('t24');
    await end('t24', 'done');
    await page.become(['other']);
    await never(page, ['files'], STALE);
    await count('t24', 'files', 'done', 2);
    await never(page, ['files'], STALE / 2);
    await page.become(['files', 'other']);
    // An end message that comes late removes the mark.
    await end('t24', 'done');
    await page.become(['other'], 1000);
    clean(page);
  },

};

// These need a quiet server, stop it, or need the focus.
const alone = {
  async 'a stale register shows no rate and no time left'() {
    const move = (value) => send('PUT', 'speed/reg/files', { type: 'progress', value, total: 100, source: 'worker' });
    await move(1);
    const page = await show('speed');
    const moves = () => page.evaluate(`document.querySelector('.left').textContent !== '' && document.querySelector('.rate').textContent !== ''`);
    for (let value = 2; value < 9; value++) {
      await sleep(900);
      await move(value);
    }
    await until('a rate', moves);
    await page.become(['files']);
    assert.equal(await page.evaluate(`document.querySelector('.left').textContent + document.querySelector('.rate').textContent`), '');
    clean(page);
  },

  async 'the stale mark appears without an event from the server'() {
    // An event of any tab makes a drawing, so nobody sends one here.
    await count('none', 'files', 'quiet');
    const page = await show('none');
    await count('none', 'files', 'quiet');
    await page.become([], 1000);
    await page.become(['files']);
    clean(page);
  },

  async 'without a connection nothing new becomes stale, and the rest stays as it was'() {
    await count('lost', 'before', 'quiet');
    await count('lost', 'after', 'busy');
    const page = await show('lost');
    const beat = setInterval(() => count('lost', 'after', 'busy').catch(() => {}), 300);
    await page.become(['before']);
    clearInterval(beat);
    await count('lost', 'after', 'busy');
    await stopServer();
    await until('the page is not live', () => page.evaluate(`!document.getElementById('Connection').hidden`), 1000);
    await never(page, ['after'], 7000); // The text of an age of 2 s changes at 7.5 s.
    assert.deepEqual(await page.stale(), ['before']);
    assert.equal(await page.evaluate(`document.querySelector('.stale .age').textContent`), '5 s ago');
    await startServer(base.slice('http://'.length));
    await page.become(['before', 'after'], 5000);
  },

  async 'a stale cell is dimmed, legible in both themes, and shows its age at each width'() {
    const page = await show('many', { rewrite: examples });
    await until('the cells show', () => page.evaluate(`document.querySelectorAll('.stale').length === 14`));
    for (const theme of ['dark', 'light']) {
      await page.theme(theme);
      await sleep(400);
      const { low, same } = await page.evaluate(measure);
      assert.deepEqual([low, same], [[], []], theme);
    }
    for (const touch of [false, true]) {
      await page.call('Emulation.setTouchEmulationEnabled', { enabled: touch });
      for (const width of [320, 700, 1280]) {
        await page.call('Emulation.setDeviceMetricsOverride', { width, height: 720, deviceScaleFactor: 1, mobile: false });
        await sleep(200);
        assert.deepEqual(await page.evaluate(outside(touch)), [], `width ${width}, touch ${touch}`);
      }
    }
    clean(page);
  },
};

const long = `${'long-'.repeat(12)}name`;
const html = '<b>bold</b>';
// Each register is there two times: from "gone", which was silent for 20
// minutes, and with "-live" after its name from "here".
const registers = [
  ['files', 'progress', { value: 84, total: 200 }], ['pages', 'progress', { value: 120, total: 120 }],
  ['errors', 'counter', { value: 3 }], ['branch', 'text', { value: 'feature/example' }],
  ...['idle', 'running', 'ok', 'warn', 'error'].map((name) => [name, 'status', { state: name, text: 'An example' }]),
  ['summary', 'text', { value: 'The quick brown fox jumps over the lazy dog. '.repeat(9) }],
];
function examples({ url, body }) {
  if (!url.endsWith('/api/state')) return null;
  const reply = JSON.parse(body);
  const ago = (minutes) => new Date(Date.parse(reply.server_time) - minutes * 60_000).toISOString();
  const all = [
    ...registers.map((one) => [...one, 'gone']), ...registers.map(([name, ...one]) => [`${name}-live`, ...one, 'here']),
    [long, 'counter', { value: 7 }, 'gone', 80], [html, 'counter', { value: 8 }, 'gone', 3000],
    ['source', 'counter', { value: 9 }, long], ['tag', 'counter', { value: 9 }, html],
    ['asks', 'status', { state: 'blocked', text: 'Approve the plan' }, 'waits'],
  ];
  reply.stale_seconds = 600;
  reply.tabs = [{
    name: 'many',
    log: [{ id: 1, time: reply.server_time, source: 'here', level: 'info', text: 'An example' }],
    sources: ['gone', 'here', 'waits', long, html].map((name) => ({ name, last_seen: ago(name === 'here' ? 0 : 20), ended: false })),
    registers: all.map(([name, type, value, source, minutes = 20], i) => ({
      name, type, value, source, order: i + 1, size: null, samples: [], updated: ago(source === 'here' ? 0 : minutes),
    })),
  }];
  return { body: JSON.stringify(reply) };
}

// measure gives the parts of stale cells with a contrast below 4.5, and those
// that are not dimmed: they have the colour of the same part of a fresh cell, or
// more contrast. The light colour of warn has little contrast when it is fresh,
// so there only the colour goes. Opacity counts.
const measure = `(() => {
  const canvas = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
  const rgb = (colour) => { canvas.fillStyle = colour; canvas.fillRect(0, 0, 1, 1); return [...canvas.getImageData(0, 0, 1, 1).data].slice(0, 3); };
  const light = (c) => c.map((x) => x / 255).map((x) => (x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4))
    .reduce((sum, x, i) => sum + x * [0.2126, 0.7152, 0.0722][i], 0);
  const ratio = (a, b) => { const [x, y] = [light(a), light(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
  const back = (part) => { const own = getComputedStyle(part).backgroundColor; return own === 'rgba(0, 0, 0, 0)' ? back(part.parentElement) : rgb(own); };
  const opacity = (part) => (part ? getComputedStyle(part).opacity * opacity(part.parentElement) : 1);
  const contrast = (part) => {
    const behind = back(part);
    const solid = opacity(part);
    return ratio(rgb(getComputedStyle(part).color).map((x, i) => x * solid + behind[i] * (1 - solid)), behind);
  };
  const colour = (part) => rgb(getComputedStyle(part).color).join();
  const parts = (cell) => [...cell.querySelectorAll('.head > *, .main > *, .foot > *, .value, .note')];
  const bar = (cell) => { const inner = cell.querySelector('.bar')?.shadowRoot.querySelector('.indicator'); return inner && getComputedStyle(inner).backgroundColor; };
  const cells = [...document.querySelectorAll('.cell')];
  const low = [], same = [];
  for (const cell of document.querySelectorAll('.stale')) {
    const name = cell.querySelector('.name').textContent;
    const check = () => parts(cell).forEach((part) => { if (contrast(part) < 4.5) low.push([name, part.className, contrast(part)]); });
    check();
    if (cell.tabIndex === 0) { cell.focus(); check(); cell.blur(); }
    const fresh = cells.find((other) => other.querySelector('.name').textContent === name + '-live');
    if (!fresh) continue;
    for (const part of parts(cell)) {
      const twin = fresh.querySelector('.' + part.classList[0]);
      if (part.className === 'age') continue;
      if (contrast(part) > contrast(twin) || colour(part) === colour(twin)) same.push([name, part.className]);
    }
    if (bar(cell) && bar(cell) === bar(fresh)) same.push([name, 'bar']);
  }
  return { low, same };
})()`;

// outside gives the stale cells whose age is not fully visible in its cell, is
// not beside or below the source, or leaves too little of the name.
const outside = (touch) => `[...document.querySelectorAll('.stale')].filter((cell) => {
  const card = cell.firstChild.getBoundingClientRect();
  const age = cell.querySelector('.age');
  const box = age.getBoundingClientRect();
  const name = cell.querySelector('.name');
  const source = cell.querySelector('.source').getBoundingClientRect();
  const button = cell.querySelector('.remove').getBoundingClientRect();
  const beside = Math.abs(box.top - source.top) < 1 && box.left - source.right <= 9;
  const below = Math.abs(box.left - source.left) < 1 && Math.abs(box.top - source.bottom) < 1;
  const overlapsButton = box.right > button.left && box.top < button.bottom && box.bottom > button.top;
  return !/^(20 min|1 h 20 min|2 days) ago$/.test(age.textContent) || box.width === 0 || age.scrollWidth > age.clientWidth ||
    box.left < card.left || box.right > card.right || box.top < card.top || box.bottom > card.bottom ||
    (!beside && !below) || (name.scrollWidth > name.clientWidth && name.clientWidth < 60) ||
    (${touch} && overlapsButton);
}).map((cell) => cell.innerText)`;

// The screenshots are for a person. They check nothing.
async function screenshots() {
  const page = await show('many', { rewrite: examples });
  for (const theme of ['dark', 'light']) {
    await page.theme(theme);
    for (const [name, width] of [['wide', 1280], ['narrow', 420]]) {
      await page.call('Emulation.setDeviceMetricsOverride', { width, height: 800, deviceScaleFactor: 2, mobile: false });
      await sleep(500);
      writeFileSync(path.join(shots, `stale-${name}-${theme}.png`), await page.screenshot());
    }
  }
}

let failed = 0;
await startServer();
const browser = await launch();
try {
  const attempt = async ([name, run]) => {
    try {
      await run();
      console.log(`ok   ${name}`);
    } catch (err) {
      failed++;
      console.log(`FAIL ${name}\n${err.stack}`);
      await browser.report();
    }
  };
  await Promise.all(Object.entries(together).map(attempt));
  await browser.closePages();
  for (const test of Object.entries(alone)) {
    await attempt(test);
    await browser.closePages();
  }
  if (shots) await screenshots();
} finally {
  await browser.close();
  await stopServer();
  rmSync(work, { recursive: true, force: true });
}
process.exitCode = failed > 0 ? 1 : 0;
