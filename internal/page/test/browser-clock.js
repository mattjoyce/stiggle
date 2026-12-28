// Tests of clocks in a real Chrome and with a Stiggle server on its own port.
//   node internal/page/test/browser-clock.js [directory for screenshots]
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { launch, sleep, until } from './chrome.js';

const STALE = 4000;
const shots = process.argv[2];
if (shots) mkdirSync(shots, { recursive: true });
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-clock-'));
const program = path.join(work, process.platform === 'win32' ? 'stiggle.exe' : 'stiggle');
const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !name.startsWith('STIGGLE_')));
execFileSync('go', ['build', '-o', program, '.'], { cwd: path.join(import.meta.dirname, '../../..'), stdio: 'inherit' });
const server = spawn(program, ['serve', '--addr', '127.0.0.1:0', '--db', 'clock.db', '--stale', `${STALE}ms`], {
  cwd: work, env, stdio: ['ignore', 'pipe', 'inherit'],
});
const exited = once(server, 'exit');
let browser;
let base;

async function send(method, target, value) {
  const reply = await fetch(`${base}/api/tabs/${target}`, { method, body: JSON.stringify({ source: 'worker', ...value }) });
  assert.equal(reply.status, 200, await reply.clone().text());
}
const timer = (tab, name, action) => send('PUT', `${tab}/reg/${name}`, { type: 'timer', action });
const countdown = (tab, seconds) => send('PUT', `${tab}/reg/deadline`, { type: 'countdown', seconds });
const snapshot = async () => (await fetch(`${base}/api/state`)).json();
const selector = (name) => `[...document.querySelectorAll('#Registers .cell')]
  .find((cell) => cell.querySelector('.name').textContent === ${JSON.stringify(name)})`;
const onPage = (page, name) => page.evaluate(`(() => {
  const cell = ${selector(name)};
  return cell && [cell.querySelector('.value').textContent, cell.dataset.clock, cell.classList.contains('stale')];
})()`);
const shortTime = (seconds) => `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
const clean = (page) => assert.deepEqual(page.problems, []);
const waitFor = (page, name, state) => until(`${name} is ${state}`, async () => (await onPage(page, name))?.[1] === state);

async function show(tab, { offset, script, rewrite } = {}) {
  if (offset) script = `const actualNow = Date.now; Date.now = () => actualNow() + ${offset};`;
  const url = `${base}/#${tab}`;
  const page = await browser.open(script ? 'about:blank' : url, { rewrite });
  if (script) {
    await page.call('Page.addScriptToEvaluateOnNewDocument', { source: script });
    await page.call('Page.navigate', { url });
  }
  await until('the page shows values', () => page.evaluate(
    `document.getElementById('Connection')?.hidden && document.querySelectorAll('#Registers .cell').length > 0`));
  return page;
}

async function ticks() {
  await timer('timing', 'build', 'start');
  await sleep(500); // Two phases in the same page must both meet their boundaries.
  await timer('timing', 'upload', 'start');
  // A writer that waits for the user does not become stale.
  await send('PUT', 'timing/reg/writer', { type: 'status', state: 'blocked' });
  const tab = (await snapshot()).tabs.find(({ name }) => name === 'timing');
  const started = tab.registers.map(({ value }) => Date.parse(value.started));
  const east = 5 * 3600_000;
  const west = -8 * 3600_000;
  const [a, b] = await Promise.all([show('timing', { offset: east }), show('timing', { offset: west })]);
  const clocks = await Promise.all([a.evaluate('Date.now()'), b.evaluate('Date.now()')]);
  assert.ok(Math.abs(clocks[0] - clocks[1] - (east - west)) < 1000);
  // Compare two pictures away from the boundary, where network latency and
  // animation frames can put the two pages on opposite sides of a second.
  await until('the middle of the second', () => {
    const phase = (Date.now() - started[0]) % 1000;
    return phase > 350 && phase < 550;
  });
  const [left, right] = await Promise.all([onPage(a, 'build'), onPage(b, 'build')]);
  assert.deepEqual(left, right, 'T20: the two pages agree');
  assert.deepEqual(left, [shortTime(Math.floor((Date.now() - started[0]) / 1000)), 'running', false]);

  const { seq } = await snapshot();
  const changes = await a.evaluate(`(async () => {
    const values = [...document.querySelectorAll('.clock .value')];
    const seen = values.map(() => []);
    const end = performance.now() + 3250;
    while (performance.now() < end) {
      await new Promise(requestAnimationFrame);
      const now = Date.now() - ${east};
      for (const [i, part] of values.entries()) {
        const seconds = Number(part.textContent.split(':').at(-1));
        if (seen[i].at(-1)?.[0] !== seconds) seen[i].push([seconds, now]);
      }
    }
    return seen;
  })()`);
  for (const [i, seen] of changes.entries()) {
    assert.ok(seen.length >= 3, JSON.stringify(seen));
    for (let step = 1; step < seen.length; step++) {
      const [seconds, now] = seen[step];
      const late = now - started[i] - seconds * 1000;
      assert.equal(seconds, seen[step - 1][0] + 1, JSON.stringify(seen));
      assert.ok(late >= -100 && late < 320, `second ${seconds} of clock ${i}: ${late} ms from its boundary`);
    }
  }
  assert.equal((await snapshot()).seq, seq, 'no events were sent');
  assert.deepEqual((await onPage(a, 'build')).slice(1), ['running', false], 'the timer of a blocked writer continues');

  await timer('timing', 'build', 'stop');
  await waitFor(a, 'build', 'stopped');
  const stopped = await onPage(a, 'build');
  const stored = (await snapshot()).tabs.find(({ name }) => name === 'timing').registers[0].value;
  assert.equal(stopped[0], shortTime(Math.floor(stored.elapsed_ms / 1000)));
  await sleep(1100);
  assert.deepEqual(await onPage(a, 'build'), stopped);
  await timer('timing', 'build', 'reset');
  await until('reset to zero and stopped', async () => (await onPage(a, 'build')).join() === '0:00,stopped,false');

  assert.equal((await onPage(a, 'upload'))[1], 'running');
  await send('POST', 'timing/end', {});
  await waitFor(a, 'upload', 'stopped');
  const ended = await onPage(a, 'upload');
  await sleep(STALE + 1100);
  assert.deepEqual(await onPage(a, 'upload'), ended, 'the end message stops a timer, and it does not become stale');
  [a, b].forEach(clean);
}

async function stale() {
  await timer('quiet', 'build', 'start');
  await countdown('quiet', 6);
  await send('PUT', 'quiet/reg/files', { type: 'counter', inc: 1 });
  const tab = (await snapshot()).tabs.find(({ name }) => name === 'quiet');
  const cutoff = Date.parse(tab.sources[0].last_seen) + STALE;
  const elapsed = Math.floor((cutoff - Date.parse(tab.registers[0].value.started)) / 1000);
  // Without the drawing of each second, only the clocks cause a drawing.
  const page = await show('quiet', { script: 'window.setInterval = () => 0;' });
  await waitFor(page, 'deadline', 'left');
  assert.equal((await onPage(page, 'build'))[1], 'running');
  await page.evaluate(`(() => {
    window.mixed = [];
    const look = () => {
      const marks = [...document.querySelectorAll('#Registers .cell')].map((cell) => cell.classList.contains('stale'));
      marks.push([...document.querySelectorAll('#Strip .badge')].some((badge) => badge.textContent.includes('3')));
      if (new Set(marks).size > 1) mixed.push(marks.join());
      requestAnimationFrame(look);
    };
    look();
  })()`);
  await waitFor(page, 'build', 'held');
  const held = [shortTime(elapsed), 'held', true];
  assert.deepEqual(await onPage(page, 'build'), held);
  assert.deepEqual((await onPage(page, 'deadline')).slice(1), ['left', true]);
  assert.deepEqual(await page.evaluate('window.mixed'), [], 'all of the page becomes stale in one drawing');
  const fresh = await show('quiet');
  await until('the stale deadline goes at least one second overdue', async () => {
    const [value, state, dim] = await onPage(page, 'deadline');
    return value !== '0:00' && state === 'overdue' && dim;
  });
  for (const one of [page, fresh]) {
    assert.deepEqual(await onPage(one, 'build'), held);
    assert.deepEqual((await onPage(one, 'deadline')).slice(1), ['overdue', true]);
    clean(one);
  }
}

const markup = '<img src=x onerror=alert(1)>';
function examples({ url, body }) {
  if (!url.endsWith('/api/state')) return;
  const state = JSON.parse(body);
  const now = Date.parse(state.server_time);
  const at = (ms) => new Date(now + ms).toISOString();
  const data = [
    ['build', 'timer', { running: true, started: at(-247_000), elapsed_ms: 0 }, 'active'],
    ['tests', 'timer', { running: false, elapsed_ms: 3_723_000 }, 'active'],
    ['import', 'timer', { running: true, started: at(-144_000), elapsed_ms: 0 }, 'quiet'],
    ['review', 'countdown', { deadline: at(568_000) }, 'active'],
    ['publish', 'countdown', { deadline: at(-96_000) }, 'active'],
    ['backup', 'timer', { running: false, elapsed_ms: Number.MAX_SAFE_INTEGER }, 'active'],
    ['archive', 'countdown', { deadline: '9999-12-31T23:59:59.999999999Z' }, 'active'],
    ['version', 'countdown', { deadline: markup }, 'active'],
  ];
  state.tabs = [{
    name: 'examples', log: [{ id: 1, time: at(0), source: 'active', level: 'info', text: 'Build started' }],
    sources: [{ name: 'active', last_seen: at(0), ended: true }, { name: 'quiet', last_seen: at(-80_000), ended: false }],
    registers: data.map(([name, type, value, source], i) => ({ name, type, value, source, order: i + 1, updated: at(-3000), size: null })),
  }];
  return { body: JSON.stringify(state) };
}

async function looks() {
  const page = await show('examples', { rewrite: examples });
  const resize = (width, height = 720) => page.call('Emulation.setDeviceMetricsOverride', {
    width, height, deviceScaleFactor: 1, mobile: false,
  });
  const check = async () => {
    const sizes = await page.evaluate(`[...document.querySelectorAll('.clock .value')].map((part) => ({
      cut: part.scrollWidth > part.clientWidth, digits: getComputedStyle(part).fontVariantNumeric,
      font: parseFloat(getComputedStyle(part).fontSize), width: part.closest('.cell').clientWidth,
    }))`);
    assert.equal(sizes.length, 7);
    assert.ok(sizes.every(({ cut, digits, font, width }, i) =>
      (i >= 5 && width < 220 || !cut) && digits === 'tabular-nums' && font >= 12), JSON.stringify(sizes));
    return sizes[0].width;
  };
  assert.equal(await page.evaluate(`${selector('version')}.querySelector('.value').textContent`), JSON.stringify({ deadline: markup }));
  assert.equal(await page.evaluate(`document.querySelectorAll('#Registers img, #Registers [aria-live], #Registers [role="status"], #Registers [role="alert"]').length`), 0);
  for (const theme of ['dark', 'light']) {
    await page.theme(theme);
    for (const [size, width] of [['wide', 1024], ['phone', 390]]) {
      await resize(width, 960);
      const cell = await check();
      assert.ok(Math.abs(cell - width / 4) < 2, `cell is ${cell}px`);
      if (shots) writeFileSync(path.join(shots, `clock-${theme}-${size}.png`), await page.screenshot());
    }
  }
  await resize(800);
  const toggle = `[...document.querySelectorAll('#Tools wa-button')].find((button) => button.title.startsWith('Put the log'))`;
  await until('the split button is visible', () => page.evaluate(`${toggle}?.hidden === false`));
  await page.evaluate(`(async () => {
    ${toggle}.click();
    const split = document.querySelector('#Split');
    await split.updateComplete;
    split.position = 10;
  })()`);
  await until('a narrow pane beside the log', () => page.evaluate(`document.getElementById('Registers').clientWidth < 90`));
  assert.equal(await check(), 92);
  const backup = selector('backup');
  await until('the long clock can get the focus', () => page.evaluate(`${backup}.tabIndex === 0`));
  assert.equal(await page.evaluate(`(() => {
    const cell = ${backup};
    cell.focus();
    const clock = cell.querySelector('.value');
    return clock.scrollWidth === clock.clientWidth;
  })()`), true);
  clean(page);
}

// A timer that started while the clock of the server was wrong.
async function ahead() {
  const rewrite = ({ url, body }) => {
    if (!url.endsWith('/api/state')) return;
    const state = JSON.parse(body);
    const started = new Date(Date.parse(state.server_time) + 30 * 86_400_000).toISOString();
    state.tabs = [{ name: 'ahead', log: [], sources: [{ name: 'worker', last_seen: state.server_time, ended: true }],
      registers: [{ name: 'build', type: 'timer', value: { running: true, started, elapsed_ms: 0 }, source: 'worker', order: 1, updated: state.server_time, size: null }] }];
    return { body: JSON.stringify(state) };
  };
  const page = await show('ahead', { rewrite });
  const count = await page.evaluate(`(async () => {
    const real = window.setTimeout;
    let count = 0;
    window.setTimeout = (...all) => { count++; return real(...all); };
    await new Promise((resolve) => real(resolve, 2000));
    window.setTimeout = real;
    return count;
  })()`);
  assert.ok(count < 20, `${count} timeouts in 2 seconds`);
  assert.deepEqual(await onPage(page, 'build'), ['0:00', 'running', false]);
  clean(page);
}

async function lost() {
  await timer('lost', 'build', 'start');
  await countdown('lost', 4);
  const page = await show('lost');
  await until('the new timer has counted one second', async () => (await onPage(page, 'build'))[0] === '0:01');
  clean(page);
  server.kill();
  await exited;
  await until('the page shows the loss', () => page.evaluate(`document.body.classList.contains('old')`));
  await waitFor(page, 'build', 'held');
  const held = await onPage(page, 'build');
  const left = await onPage(page, 'deadline');
  assert.deepEqual(held, ['0:01', 'held', false]);
  assert.deepEqual(left.slice(1), ['left', false]);
  await sleep(STALE);
  assert.deepEqual(await onPage(page, 'build'), held);
  assert.deepEqual(await onPage(page, 'deadline'), left);
}

let failed = 0;
try {
  const [line] = await once(server.stdout, 'data');
  base = String(line).match(/http:\/\/[\d.]+:\d+/)[0];
  browser = await launch();
  for (const [name, test] of Object.entries({
    'second boundaries without events, skewed clocks (T20), end, stop and reset': ticks,
    'a stale timer holds at the cutoff and a stale countdown passes its deadline': stale,
    'both themes, cell widths, text fallback and no live region': looks,
    'a timer that starts far in the future does not load the page': ahead,
    'a lost connection holds both clocks at the loss time': lost,
  })) {
    try {
      await test();
      console.log(`ok   ${name}`);
    } catch (err) {
      failed++;
      console.log(`FAIL ${name}\n${err.stack}`);
      await browser.report();
    }
    await browser.closePages();
  }
} finally {
  await browser?.close();
  if (server.exitCode === null && server.signalCode === null) server.kill();
  await exited;
  rmSync(work, { recursive: true, force: true });
}
process.exitCode = failed ? 1 : 0;
