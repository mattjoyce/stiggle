// Tests of the trend line in a real Chrome, with a real server that has its own
// port. Refer to browser.js, which has the tests of the full page:
//
//   node internal/page/test/browser-trend.js [directory for screenshots]
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { launch, sleep, until } from './chrome.js';

const shots = process.argv[2];
if (shots) mkdirSync(shots, { recursive: true });
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-trend-'));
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

// The server sets all times, so made samples are put into its reply on the way
// to the page. at makes them from pairs of [seconds before the reply, value].
const at = (...pairs) => (now) => pairs.map(([ago, value]) => [new Date(now - ago * 1000).toISOString(), value]);
// shape makes 60 samples with intervals that are not equal.
const shape = (value) => at(...Array.from({ length: 60 }, (_, i) => [600 - i * 10 + (i % 7) * 3, value(i)]));
const register = (name, type, value, more = {}) => ({ name, type, value, source: 'worker', samples: [], ...more });
const progress = (name, value, total, samples) => register(name, 'progress', { value, total }, { samples });
const counter = (name, value, samples) => register(name, 'counter', { value }, { samples });

function withTabs(tabs) {
  return ({ url, body }) => {
    if (!url.endsWith('/api/state')) return null;
    const state = JSON.parse(body);
    const now = Date.parse(state.server_time);
    state.tabs = Object.entries(tabs).map(([name, registers]) => ({
      name,
      log: [],
      sources: [{ name: 'worker', last_seen: state.server_time, ended: false }],
      registers: registers.map((one, i) => ({
        size: null, order: i + 1, updated: state.server_time, ...one,
        samples: typeof one.samples === 'function' ? one.samples(now) : one.samples,
      })),
    }));
    // JSON cannot write a number that is too large, but a reader can get one.
    return { body: JSON.stringify(state).replaceAll('"TOO-LARGE"', '1e999') };
  };
}

// The problems of the line in one cell, as text for the browser.
const problems = `(cell) => {
  const line = cell.querySelector('.trend');
  if (!line) return [];
  const own = line.getBoundingClientRect();
  const card = cell.firstChild.getBoundingClientRect();
  const name = cell.querySelector('.name').textContent;
  const out = [];
  if (own.width > 0 && (own.left < card.left || own.right > card.right || own.top < card.top || own.bottom > card.bottom - 0.5)) out.push(name + ' leaves its cell');
  for (const part of cell.querySelectorAll('.head > *, .main > :not(.trend), .foot > *, .bar, .card > .value')) {
    const box = part.getBoundingClientRect();
    if (box.width > 0 && own.width > 0 && box.left < own.right - 0.5 && box.right > own.left + 0.5 && box.top < own.bottom - 0.5 && box.bottom > own.top + 0.5) out.push(name + ' covers ' + part.className);
  }
  return out;
}`;

// Texts of many lengths, each with a line.
const long = 'long-'.repeat(12) + 'name';
const busy = [
  progress('files', 84, 200, shape((i) => 24 + i + (i % 5) * 3)),
  progress('download', 734_003_200, 2_147_483_648, shape((i) => i * i * 200_000)),
  progress('almost', 199.9, 200, at([3600, 0], [3590, 150], [10, 160], [0, 199.9])),
  progress('pages', 120, 120, shape((i) => Math.min(120, i * 3))),
  progress('total-of-0', 0, 0, at([10, 0], [0, 0])),
  progress('large', 9_007_199_254_740_000, 9_007_199_254_740_991, at([10, 0], [0, 9_007_199_254_740_000])),
  // 200 units each 100 seconds: the longest time left that the page shows.
  progress('slow', 3000, 100_000, at(...Array.from({ length: 30 }, (_, i) => [(29 - i) * 100, 3000 - (29 - i) * 200]))),
  counter('errors', 3, at([600, 0], [590, 1], [100, 1], [0, 3])),
  counter('queue', 48, shape((i) => 50 + Math.round(40 * Math.sin(i / 4)))),
  counter('rows', 1_284_930, shape((i) => i * 21_000)),
  counter('balance', -1520.75, shape((i) => -i * 25 - (i % 9) * 40)),
  counter('huge', -1.7976931348623157e308, at([20, 1.7976931348623157e308], [10, 0], [0, -1.7976931348623157e308])),
  progress(long, 5000, 8000, shape((i) => i * 80)),
  register('state', 'status', { state: 'running', text: 'Part 3 of 8' }),
  register('note', 'text', { value: 'feature/example' }),
];

const lines = `Object.fromEntries([...document.querySelectorAll('.cell')].filter((cell) => cell.querySelector('.trend'))
  .map((cell) => [cell.querySelector('.name').textContent, cell.querySelector('polyline').getAttribute('points') ?? '']))`;
// The boxes of all parts of the cells that are not the line, in their cell.
const boxes = `[...document.querySelectorAll('.cell')].flatMap((cell) => {
  const from = cell.getBoundingClientRect();
  return [...cell.querySelectorAll('.card > :not(.trend), .main > :not(.trend), .foot > *')].map((part) => {
    const box = part.getBoundingClientRect();
    return [cell.querySelector('.name').textContent, part.getAttribute('class'), ...[box.left - from.left, box.top - from.top, box.width, box.height].map(Math.round),
      part.scrollWidth > part.clientWidth].join(' ');
  });
})`;

const ready = `document.getElementById('Connection').hidden && document.querySelectorAll('.cell').length > 0`;
async function show(tab, { size = [1280, 720], ...options } = {}) {
  const page = await browser.open(`${base}/#${tab}`, options);
  await resize(page, ...size);
  await until('the page shows values', () => page.evaluate(ready));
  await sleep(200); // The icons.
  return page;
}
async function resize(page, width, height) {
  await page.call('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile: false });
  await sleep(100);
}
async function shoot(page, name) {
  if (shots) writeFileSync(path.join(shots, `${name}.png`), await page.screenshot());
}
const clean = (page) => assert.deepEqual(page.problems, []);

const tests = {
  async 'the line starts with the second update, grows, and is empty after a restart'() {
    await put('job/files', { type: 'progress', value: 1, total: 10 });
    await put('job/rows', { type: 'counter', set: 5 });
    await put('job/state', { type: 'status', state: 'running' });
    const page = await show('job');
    assert.deepEqual(await page.evaluate(lines), { files: '', rows: '' }, '1 sample');
    assert.equal(await page.evaluate(`document.querySelectorAll('.trend').length`), 2);
    const area = `[...document.querySelectorAll('.trend')].map((line) => JSON.stringify(line.getBoundingClientRect()))`;
    const before = [await page.evaluate(boxes), await page.evaluate(area)];

    await sleep(20);
    await put('job/files', { type: 'progress', value: 3, total: 10 });
    await put('job/rows', { type: 'counter', set: 9 });
    await until('2 samples make a line', async () => Object.values(await page.evaluate(lines)).every((points) => points !== ''));
    assert.deepEqual(await page.evaluate(lines), { files: '0,20 100,0', rows: '0,20 100,0' });
    // Only the texts that changed can have a different width.
    const places = (all) => all.map((box) => box.split(' ').filter((_, i) => i !== 4).join(' '));
    assert.deepEqual(places(await page.evaluate(boxes)), places(before[0]), 'no part moved');
    assert.equal((await page.evaluate(area))[1], before[1][1], 'the counter line has the same area');

    await sleep(20);
    await put('job/rows', { type: 'counter', set: 7 });
    await until('a later update changes the line', async () => (await page.evaluate(lines)).rows.split(' ').length === 3);
    assert.match((await page.evaluate(lines)).rows, /^0,20 [\d.]+,0 100,10$/);

    const address = base.slice('http://'.length);
    const db = `${starts}.db`;
    await stopServer();
    await startServer(address, db);
    await until('the lines are empty', async () => (await page.evaluate(ready)) && Object.values(await page.evaluate(lines)).join('') === '', 20_000);
    assert.match(await page.evaluate(`document.getElementById('Registers').innerText`), /30%\s+3 \/ 10[\s\S]+7/);
    await put('job/rows', { type: 'counter', set: 8 });
    await sleep(20);
    await put('job/rows', { type: 'counter', set: 6 });
    await until('the line comes back', async () => (await page.evaluate(lines)).rows !== '');
    // The lost connection is in the console. Nothing else must be there.
    assert.deepEqual(page.problems.filter((problem) => !problem.includes('/api/')), []);
  },

  async 'no samples from a server can make a wrong line'() {
    const none = { none: undefined, empty: [], nothing: null, one: at([0, 1]), instant: at([5, 1], [5, 9]), broken: [null, 3, {}, [], ['x', 1], ['y', 2]] };
    const some = {
      two: at([10, 1], [0, 2]),
      equal: at([20, 7], [10, 7], [0, 7]),
      'same-time': at([10, 1], [10, 5], [0, 3]),
      huge: at([20, -1e300], [10, 0], [0, 1e300]),
      largest: at([10, -Number.MAX_VALUE], [0, Number.MAX_VALUE]),
      negative: at([10, -30], [0, -10]),
      mixed: (now) => [null, ...at([10, 1])(now), ['x', 9], [new Date(now).toISOString(), 'x'], [new Date(now).toISOString(), 'TOO-LARGE'], ...at([0, 2])(now)],
    };
    const m = Object.entries({ ...none, ...some }).map(([name, samples]) => counter(name, 1, samples));
    const page = await show('m', { rewrite: withTabs({ m }) });
    const got = await page.evaluate(lines);
    for (const name of Object.keys(none)) assert.equal(got[name], '', name);
    for (const name of Object.keys(some)) assert.match(got[name], /^0,[\d.]+( [\d.]+,[\d.]+)* 100,[\d.]+$/, name);
    assert.equal(got.equal, '0,10 50,10 100,10');
    assert.equal(got.mixed, '0,20 100,0');
    clean(page);
  },

  async 'the same register is not drawn again'() {
    await put('still/a', { type: 'counter', set: 1 });
    await put('still/b', { type: 'counter', set: 1 });
    await sleep(20);
    await put('still/a', { type: 'counter', set: 2 });
    await put('still/b', { type: 'counter', set: 2 });
    const page = await show('still');
    await sleep(500);
    await page.evaluate(`window.drawn = [];
      for (const line of document.querySelectorAll('polyline')) {
        new MutationObserver(() => drawn.push(line.closest('.cell').querySelector('.name').textContent)).observe(line, { attributes: true });
      }`);
    await sleep(2500);
    assert.deepEqual(await page.evaluate('drawn'), [], 'the page draws each second');
    await put('still/b', { type: 'counter', set: 3 });
    await until('the changed line is drawn', async () => (await page.evaluate('drawn')).length > 0);
    await sleep(1500);
    assert.deepEqual(await page.evaluate('drawn'), ['b']);
    clean(page);
  },

  async 'the line stays in its cell and takes no room from a text'() {
    const page = await show('m', { rewrite: withTabs({ m: busy }) });
    for (const width of [160, 210, 320, 420, 700, 1280, 1920]) {
      await resize(page, width, 900);
      await sleep(1100); // The next drawing.
      const wrong = await page.evaluate(`[...document.querySelectorAll('.cell')].flatMap(${problems})`);
      assert.deepEqual(wrong, [], `width ${width}`);
      const [widths, smallest] = await page.evaluate(`[[...document.querySelectorAll('.trend')].map((line) => Math.round(line.getBoundingClientRect().width)),
        Math.min(...[...document.querySelectorAll('.cell')].map((cell) => cell.getBoundingClientRect().width))]`);
      console.log(`    ${width}: cells from ${Math.round(smallest)} px, lines ${widths.join(' ')}`);
      // At the smallest cell of the grid a usual progress still has a line.
      if (width >= 210) assert.ok(widths[0] >= 20, `the line of files is ${widths[0]} px at ${width}`);

      // Without the lines, each other part has the same box.
      const shown = await page.evaluate(boxes);
      await page.evaluate(`document.querySelectorAll('.trend').forEach((line) => { line.style.display = 'none'; })`);
      assert.deepEqual(await page.evaluate(boxes), shown, `width ${width}`);
      await page.evaluate(`document.querySelectorAll('.trend').forEach((line) => { line.style.display = ''; })`);

      // An open cell wraps its texts.
      const [opened, inOpen] = await page.evaluate(`(() => {
        const cells = [...document.querySelectorAll('.cell[tabindex]')].filter((cell) => cell.querySelector('.trend'));
        const wrong = cells.flatMap((cell) => {
          cell.focus();
          const found = (${problems})(cell);
          cell.blur();
          return found;
        });
        return [cells.length, wrong];
      })()`);
      assert.ok(opened > 0, `no cell to open at ${width}`);
      assert.deepEqual(inOpen, [], `open cell, width ${width}`);
    }
    clean(page);
  },

  async 'the line is visible in both themes, and a screen reader does not get it'() {
    const page = await show('m', { rewrite: withTabs({ m: busy }) });
    const seen = new Set();
    for (const theme of ['dark', 'light']) {
      await page.theme(theme);
      await sleep(400);
      const [stroke, ratios] = await page.evaluate(`(() => {
        const canvas = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
        const light = (colour) => {
          canvas.fillStyle = colour;
          canvas.fillRect(0, 0, 1, 1);
          return [...canvas.getImageData(0, 0, 1, 1).data].slice(0, 3).map((x) => x / 255)
            .map((x) => (x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4)).reduce((sum, x, i) => sum + x * [0.2126, 0.7152, 0.0722][i], 0);
        };
        const ratio = (a, b) => { const [x, y] = [light(a), light(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
        const back = (part) => { const own = getComputedStyle(part).backgroundColor; return own === 'rgba(0, 0, 0, 0)' ? back(part.parentElement) : own; };
        const all = [...document.querySelectorAll('polyline')];
        return [getComputedStyle(all[0]).stroke, all.map((line) => ratio(getComputedStyle(line).stroke, back(line.closest('.card'))))];
      })()`);
      seen.add(stroke);
      console.log(`    ${theme}: ${stroke}, ${Math.min(...ratios).toFixed(1)}:1`);
      assert.ok(Math.min(...ratios) >= 3, `${theme}: ${Math.min(...ratios)}`);
    }
    assert.equal(seen.size, 2, 'the colour follows the theme');
    assert.equal(await page.evaluate(`[...document.querySelectorAll('.trend')].every((line) => line.getAttribute('aria-hidden') === 'true')`), true);
    const { nodes } = await page.call('Accessibility.getFullAXTree');
    const byId = new Map(nodes.map((node) => [node.nodeId, node]));
    const dom = await page.call('DOM.getDocument', { depth: -1 });
    const find = (node, name) => (node.localName === name ? [node] : (node.children ?? []).flatMap((child) => find(child, name)));
    const drawn = new Set(find(dom.root, 'svg').flatMap((svg) => [svg, ...find(svg, 'polyline')]).map((node) => node.backendNodeId));
    assert.ok(drawn.size >= 20, `${drawn.size} parts of lines`);
    assert.deepEqual([...byId.values()].filter(({ ignored, backendDOMNodeId }) => !ignored && drawn.has(backendDOMNodeId)), []);
    clean(page);
  },
};

// The screenshots are for a person. They check nothing.
async function screenshots() {
  const page = await show('m', { rewrite: withTabs({ m: busy }) });
  for (const theme of ['dark', 'light']) {
    await page.theme(theme);
    for (const [name, size] of [['wide', [1280, 600]], ['narrow', [420, 800]]]) {
      await resize(page, ...size);
      await sleep(400);
      await shoot(page, `trend-${name}-${theme}`);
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
