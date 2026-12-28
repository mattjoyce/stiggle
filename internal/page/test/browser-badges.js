// Tests of the numbers on the tabs in a real Chrome, with a real server that has
// its own port and a short stale time. Refer to browser.js, which has the tests
// of the full page:
//
//   node internal/page/test/browser-badges.js [directory for screenshots]
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { launch, sleep, until } from './chrome.js';

const STALE = 2000; // ms
const LATE = 5000; // The page draws each second, but a busy computer is slow.

const shots = process.argv[2];
if (shots) mkdirSync(shots, { recursive: true });
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-badges-'));
const program = path.join(work, process.platform === 'win32' ? 'stiggle.exe' : 'stiggle');
execFileSync('go', ['build', '-o', program, '.'], { cwd: path.join(import.meta.dirname, '../../..'), stdio: 'inherit' });
const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !name.startsWith('STIGGLE_')));

let server;
let base;
let starts = 0;
// Each test has a server with no data.
async function startServer(stale = `${STALE}ms`) {
  server = spawn(program, ['serve', '--addr', '127.0.0.1:0', '--db', `${++starts}.db`, '--stale', stale], { cwd: work, env, stdio: ['ignore', 'pipe', 'inherit'] });
  const [text] = await once(server.stdout, 'data');
  base = String(text).match(/http:\/\/[\d.]+:\d+/)[0];
}
async function stopServer() {
  if (server.exitCode !== null || server.signalCode !== null) return;
  const ended = once(server, 'exit');
  server.kill();
  await ended;
}
async function send(method, where, body) {
  const reply = await fetch(`${base}/api/tabs/${where}`, { method, body: JSON.stringify(body) });
  assert.equal(reply.status, 200, await reply.clone().text());
}
const count = (tab, name, source = 'worker') => send('PUT', `${tab}/reg/${name}`, { type: 'counter', set: 1, source });
const state = (tab, name, value, source = 'worker') => send('PUT', `${tab}/reg/${name}`, { type: 'status', state: value, source });

async function show(tab, options) {
  const page = await browser.open(`${base}/#${tab}`, options);
  await until('the page shows values', () => page.evaluate(
    `document.getElementById('Connection').hidden && document.querySelectorAll('.cell').length > 0`));
  // The numbers that a user sees on each link that has some, for example
  // { 'build/': 'blocked 2, stale 3' }. A group ends with a slash.
  page.badges = () => page.evaluate(`Object.fromEntries([...document.querySelectorAll('#Strip a')]
    .map((link) => [decodeURIComponent(link.hash.slice(1)), [...link.querySelectorAll('.badge')].filter((badge) => badge.checkVisibility())
      .map((badge) => badge.classList[1].slice('badge-'.length) + ' ' + badge.innerText.trim()).join(', ')])
    .filter(([, text]) => text !== ''))`);
  page.become = async (want, limit = 2000) => {
    let got;
    await until('the numbers', async () => JSON.stringify(got = await page.badges()) === JSON.stringify(want), limit)
      .catch(() => assert.deepEqual(got, want));
  };
  return page;
}
const clean = (page) => assert.deepEqual(page.problems, []);
const resize = (page, width, height = 720, deviceScaleFactor = 1) =>
  page.call('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor, mobile: false });

const tests = {
  async 'a tab shows the number of its stale registers, also a tab that is not open and without an event (T22)'() {
    await count('open', 'files');
    for (const name of ['one', 'two', 'three']) await count('other', name, 'quiet');
    const page = await show('open');
    const fill = () => Promise.all([count('open', 'files'), ...['one', 'two', 'three'].map((name) => count('other', name, 'quiet'))]);
    await fill();
    await page.become({}, 1000);
    // Nobody sends an event now.
    await page.become({ open: 'stale 1', other: 'stale 3' }, STALE + LATE);
    await count('other', 'one', 'quiet');
    await page.become({ open: 'stale 1' }, 1000);
    clean(page);
  },

  async 'three numbers with their own colour and icon, and a group has the sums (T25)'() {
    await fillGroup();
    const page = await show('build.linux');
    await page.become({
      'build/': 'blocked 3, error 2, stale 3', 'build.linux': 'blocked 1, error 2, stale 2', 'build.windows': 'blocked 2, stale 1',
    }, STALE + LATE);
    await until('the icons load', () => page.evaluate(`[...document.querySelectorAll('.badge wa-icon')].every((icon) => icon.shadowRoot.querySelector('path'))`));
    const looks = await page.evaluate(`[...document.querySelectorAll('a[href="#build/"] .badge')].map((badge) =>
      [getComputedStyle(badge).color, badge.querySelector('wa-icon').name, badge.title])`);
    assert.equal(new Set(looks.map(([colour]) => colour)).size, 3);
    assert.deepEqual(looks.map((look) => look.slice(1)), [['hand', '3 blocked'], ['circle-xmark', '2 errors'], ['clock', '3 stale']]);
    const { nodes } = await page.call('Accessibility.getFullAXTree');
    assert.deepEqual(nodes.filter(({ role }) => role?.value === 'link').map(({ name }) => name.value),
      ['build, group, 3 blocked, 2 errors, 3 stale', 'docs', 'all tabs of build', 'linux, 1 blocked, 2 errors, 2 stale', 'windows, 2 blocked, 1 stale']);
    // A number goes when it becomes zero.
    await state('build.linux', 'ask', 'running', 'asks');
    await send('DELETE', 'build.windows');
    await page.become({ 'build/': 'error 2, stale 2', 'build.linux': 'error 2, stale 2' }, 1000);
    clean(page);
  },

  async 'without a connection the numbers stay, and nothing new becomes stale'() {
    await state('lost', 'ask', 'blocked', 'asks');
    await count('lost', 'before', 'quiet');
    await count('lost', 'after', 'busy');
    const page = await show('lost');
    const beat = setInterval(() => count('lost', 'after', 'busy').catch(() => {}), 300);
    try {
      await page.become({ lost: 'blocked 1, stale 1' }, STALE + LATE);
    } finally {
      clearInterval(beat); // It must not send to the server of the next test.
    }
    await count('lost', 'after', 'busy');
    await stopServer();
    await until('the page is not live', () => page.evaluate(`!document.getElementById('Connection').hidden`), 1000);
    for (const last = Date.now() + STALE + 2000; Date.now() < last; await sleep(100)) {
      assert.deepEqual(await page.badges(), { lost: 'blocked 1, stale 1' });
    }
    assert.equal(await page.evaluate('document.title'), 'Stiggle (not live)');
  },

  async 'the title has all that is blocked, also while nobody sees the page'() {
    await count('open', 'files');
    const page = await show('open');
    const title = (want) => until(`the title is ${want}`, async () => (await page.evaluate('document.title')) === want, 2000);
    await title('Stiggle');
    // Chrome gives a hidden page no frame.
    await page.evaluate(`window.requestAnimationFrame = () => {}`);
    await sleep(1200);
    await state('a', 'ask', 'blocked');
    await state('b', 'ask', 'blocked');
    await title('(2) Stiggle');
    await state('a', 'ask', 'ok');
    await send('DELETE', 'b');
    await title('Stiggle');
    clean(page);
  },

  async 'the strip does not move when numbers come and change, and keeps the focus'() {
    const names = Array.from({ length: 30 }, (_, i) => [`agent-${i + 10}`, `work.job-${i + 10}`]).flat();
    await Promise.all(names.map((name) => count(name, 'files')));
    const page = await show('work.job-30');
    await page.evaluate(`window.kept = [...document.querySelectorAll('#Strip a')];
      window.focused = document.querySelector('a[href="#work.job-31"]');
      focused.focus();
      document.querySelector('.strip-row').scrollLeft = 200;
      window.moves = 0;
      new MutationObserver((all) => { moves += all.length; }).observe(document.getElementById('Strip'), { childList: true, subtree: true })`);
    const places = () => page.evaluate(`[document.querySelector('header').offsetHeight, ...[...document.querySelectorAll('.strip-row')].map((row) => row.scrollLeft),
      ...[...document.querySelectorAll('#Strip a')].map((link) => { const box = link.getBoundingClientRect(); return [box.x, box.y, box.width, box.height].join(); })]`);
    const before = await places();
    assert.ok(before[1] === 200 && before[2] > 0, 'both rows have a position');
    // 100 registers is the maximum of a tab.
    const many = (tab, value, from, to) => Promise.all(Array.from({ length: to - from }, (_, i) => state(tab, `r-${from + i}`, value, 'loud')));
    await send('DELETE', 'work.job-10/reg/files');
    await many('work.job-10', 'blocked', 0, 9);
    await many('agent-12', 'error', 0, 12);
    await page.become({ 'agent-12': 'error 12', 'work/': 'blocked 9', 'work.job-10': 'blocked 9' });
    assert.deepEqual(await places(), before);
    await many('work.job-10', 'blocked', 9, 50);
    await many('work.job-10', 'error', 50, 100);
    await page.become({ 'agent-12': 'error 12', 'work/': 'blocked 50, error 50', 'work.job-10': 'blocked 50, error 50' });
    assert.deepEqual(await places(), before);
    assert.deepEqual(await page.evaluate(`[kept.every((link) => link.isConnected), document.activeElement === focused,
      !!document.querySelector('#Strip :is([aria-live], [role=status], [role=alert]) .badge'), !!document.querySelector('.badge')?.closest('[aria-live], [role=status], [role=alert]')]`),
    [true, true, false, false]);
    // A drawing in which no number changes does not touch the strip.
    await sleep(300);
    await page.evaluate('moves = 0');
    await count('agent-11', 'files');
    await sleep(1200);
    assert.equal(await page.evaluate('moves'), 0);
    clean(page);
  },

  async 'the numbers are legible in both themes, also on a tab that is selected or under the pointer'() {
    const page = await show('group.full', { rewrite: examples });
    await until('the numbers show', async () => Object.keys(await page.badges()).length > 0);
    assert.equal((await page.badges())['group.full'], 'blocked 10, error 90, stale 90', 'a stale error counts in both');
    for (const theme of ['dark', 'light']) {
      await page.theme(theme);
      await sleep(400);
      for (const link of ['#group.full', '#mixed']) {
        const at = await page.evaluate(`(() => { const part = document.querySelector('a[href="${link}"]'); part.scrollIntoView({ inline: 'nearest' });
          const box = part.getBoundingClientRect(); return { x: box.x + 9, y: box.y + 9 }; })()`);
        await page.call('Input.dispatchMouseEvent', { type: 'mouseMoved', ...at });
        await until('the pointer is there', () => page.evaluate(`document.querySelector('a[href="${link}"]').matches(':hover')`));
        const all = await page.evaluate(contrasts);
        assert.equal(all.fills, 3 - (link === '#group.full'), 'the selected tab, its group and the tab under the pointer have an area');
        assert.deepEqual(all.low, [], theme);
        assert.equal(all.colours, 3, theme);
      }
    }
    clean(page);
  },

  async 'with many tabs the names are complete and the open tab is in view, at each width'() {
    const page = await show('group.full', { rewrite: examples });
    await until('the numbers show', async () => Object.keys(await page.badges()).length > 0);
    for (const width of [1280, 700, 320]) {
      await resize(page, width);
      await sleep(300);
      assert.deepEqual(await page.evaluate(cut), [], `width ${width}`);
    }
    // The same name has the same width with no numbers, and with the largest.
    const widths = await page.evaluate(`['bare', 'full'].flatMap((name) => ['#group.' + name, '#g-' + name + '/']).map((hash) =>
      document.querySelector('a[href="' + hash + '"]').getBoundingClientRect().width)`);
    assert.equal(widths[0], widths[2], 'a tab with 10, 90 and 90, the widest text');
    assert.equal(widths[1], widths[3], 'a group with 3 digits in each number');
    // Only a name that is wider than the strip is cut, and its link is not wider.
    assert.deepEqual(await page.evaluate(`(() => {
      const label = document.querySelector('#Strip a[aria-current="page"] .strip-label');
      label.textContent = 'release-candidate-'.repeat(5);
      const link = label.closest('a');
      return [label.scrollWidth > label.clientWidth, label.getBoundingClientRect().right <= link.getBoundingClientRect().right, link.offsetWidth <= link.parentElement.clientWidth];
    })()`), [true, true, true]);
    assert.equal((await page.badges())['g-full/'], 'blocked 500, error 500, stale 500');
    clean(page);
  },

  async 'a drawing of the strip is fast with the maximum of tabs, registers and sources'() {
    await count('open', 'files');
    const page = await show('open');
    const [first, median, most] = await page.evaluate(`(async () => {
      const { createTabs } = await import('./tabs.js');
      const strip = document.createElement('nav');
      strip.id = 'Strip';
      document.body.append(strip);
      const now = Date.now();
      const list = (make) => Array.from({ length: 100 }, (_, i) => make(i));
      const states = ['ok', 'error', 'blocked', 'running'];
      const tabs = list((t) => ({ name: 'g' + (t % 10) + '.t' + (100 + t), log: [],
        sources: list((i) => ({ name: 's' + i, last_seen: new Date(now - i * 1000).toISOString(), ended: false })),
        registers: list((i) => ({ name: 'r' + i, source: 's' + i, type: 'status', value: { state: states[(t + i) % 4], text: '' } })) }));
      tabs.sort((a, b) => (a.name < b.name ? -1 : 1));
      const part = createTabs(strip);
      const times = [];
      // Each step of a second makes the numbers of all tabs different.
      for (let i = 0; i < 100; i++) {
        const began = performance.now();
        part.update({ state: { stale_seconds: 50, tabs }, tab: tabs[0], notice: '', stay: true, live: true, now: now + i * 1000, since: null });
        strip.getBoundingClientRect(); // With the layout.
        times.push(performance.now() - began);
        await new Promise((resolve) => setTimeout(resolve));
      }
      strip.remove();
      const [first, ...rest] = times;
      rest.sort((a, b) => a - b);
      return [first, rest[49], rest[94]];
    })()`);
    console.log(`    the first ${first.toFixed(1)} ms, then median ${median.toFixed(1)} ms, 95% ${most.toFixed(1)} ms`);
    assert.ok(median < 25, 'a drawing uses less than a quarter of the 100 ms that it has');
    clean(page);
  },
};

async function fillGroup() {
  await count('docs', 'pages', 'done');
  await send('POST', 'docs/end', { source: 'done' });
  await state('build.linux', 'ask', 'blocked', 'asks');
  for (const name of ['test', 'lint']) await state('build.linux', name, 'error', 'quiet');
  for (const name of ['ask', 'plan']) await state('build.windows', name, 'blocked', 'asks');
  await count('build.windows', 'files', 'quiet');
}

// examples gives 100 tabs, with what a stale time of 10 minutes shows.
function examples({ url, body }) {
  if (!url.endsWith('/api/state')) return null;
  const reply = JSON.parse(body);
  const now = reply.server_time;
  const old = new Date(Date.parse(now) - 3_600_000).toISOString();
  const tab = (name, blocked, error, stale, ok = 0) => {
    // The stale registers are the errors first. A blocked source is not stale.
    const registers = [
      ...Array(error).fill('error'), ...Array(Math.max(ok, stale - error)).fill('ok'), ...Array(blocked).fill('blocked'),
    ].map((value, i) => ({
      name: `step-${i + 1}`, order: i + 1, type: 'status', value: { state: value, text: 'An example' }, size: null, samples: [],
      source: value === 'blocked' ? 'asks' : i < stale ? 'gone' : 'here', updated: i < stale ? old : now,
    }));
    const sources = [['asks', now], ['gone', old], ['here', now]].map(([source, seen]) => ({ name: source, last_seen: seen, ended: false }));
    return { name, sources, registers, log: [{ id: 1, time: now, source: 'here', level: 'info', text: 'An example' }] };
  };
  const tabs = [
    tab('group.full', 10, 90, 90), tab('group.bare', 0, 0, 0, 1), tab('mixed', 2, 1, 3), tab('docs', 0, 0, 0, 3), tab('notes', 0, 0, 4), tab('website', 1, 0, 0, 2),
    tab('g-bare.one', 0, 0, 0, 1), ...Array.from({ length: 10 }, (_, i) => tab(`g-full.job-${i}`, 50, 50, 50)),
    ...Array.from({ length: 41 }, (_, i) => tab(`group.job-${i + 10}`, ...[[0, 0, 0, 2], [0, 0, 2], [1, 0, 0, 1], [0, 2, 0], [1, 1, 1]][i % 5])),
    ...Array.from({ length: 42 }, (_, i) => tab(`agent-${i + 10}`, ...[[0, 0, 0, 2], [0, 0, 12], [0, 0, 0, 1], [1, 0, 0], [0, 1, 3]][i % 5])),
  ];
  assert.equal(tabs.length, 100);
  reply.stale_seconds = 600;
  reply.tabs = tabs.sort((a, b) => (a.name < b.name ? -1 : 1));
  return { body: JSON.stringify(reply) };
}

// contrasts gives the numbers with a contrast below 4.5, how many colours they
// have, and how many links have an area of a different colour.
const contrasts = `(() => {
  const canvas = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
  const rgb = (colour) => { canvas.fillStyle = colour; canvas.fillRect(0, 0, 1, 1); return [...canvas.getImageData(0, 0, 1, 1).data].slice(0, 3); };
  const light = (c) => rgb(c).map((x) => x / 255).map((x) => (x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4))
    .reduce((sum, x, i) => sum + x * [0.2126, 0.7152, 0.0722][i], 0);
  const ratio = (a, b) => { const [x, y] = [light(a), light(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
  const own = (part) => getComputedStyle(part).backgroundColor;
  const back = (part) => (own(part) === 'rgba(0, 0, 0, 0)' ? back(part.parentElement) : own(part));
  const badges = [...document.querySelectorAll('.badge')];
  const low = badges.map((badge) => [badge.title, badge.closest('a').hash, ratio(getComputedStyle(badge).color, back(badge))]).filter(([, , value]) => value < 4.5);
  const colours = new Set(badges.map((badge) => getComputedStyle(badge).color)).size;
  const fills = [...document.querySelectorAll('#Strip a')].filter((link) => own(link) !== 'rgba(0, 0, 0, 0)').length;
  return { low, colours, fills };
})()`;

// cut gives the names and numbers that are not complete, and the current links
// that are out of view. 24 pixels is the part of a link that a scroll bar leaves.
const cut = `[...document.querySelectorAll('#Strip a')].flatMap((link) => {
  const label = link.querySelector('.strip-label');
  const box = link.getBoundingClientRect();
  const row = link.parentElement.getBoundingClientRect();
  const out = link.hasAttribute('aria-current') && (box.left < row.left - 1 || box.right > row.right + 1);
  const numbers = [...link.querySelectorAll('.badge')].some((badge) => {
    const { left, right, bottom } = badge.getBoundingClientRect();
    return left < box.left || right > box.right || bottom > box.top + 24;
  });
  return label.scrollWidth > label.clientWidth || out || numbers ? [link.hash] : [];
})`;

// The screenshots are for a person. They check nothing.
async function screenshots() {
  const page = await show('group.job-14', { rewrite: examples });
  for (const theme of ['dark', 'light']) {
    await page.theme(theme);
    for (const [name, width] of [['many', 1280], ['narrow', 420]]) {
      await resize(page, width, 420, 2);
      await sleep(400);
      writeFileSync(path.join(shots, `badges-${name}-${theme}.png`), await page.screenshot());
    }
  }
  await browser.closePages();
  await fillGroup();
  const small = await show('build.linux');
  await sleep(STALE + 1500);
  await resize(small, 1000, 420, 2);
  for (const theme of ['dark', 'light']) {
    await small.theme(theme);
    await sleep(400);
    writeFileSync(path.join(shots, `badges-few-${theme}.png`), await small.screenshot());
  }
}

let failed = 0;
const browser = await launch();
try {
  for (const [name, run] of Object.entries(tests)) {
    await startServer(/focus|title/.test(name) ? '10m' : undefined);
    try {
      await run();
      console.log(`ok   ${name}`);
    } catch (err) {
      failed++;
      console.log(`FAIL ${name}\n${err.stack}`);
      await browser.report();
    }
    await browser.closePages();
    await stopServer();
  }
  if (shots) {
    await startServer();
    await screenshots();
  }
} finally {
  await browser.close();
  await stopServer();
  rmSync(work, { recursive: true, force: true });
}
process.exitCode = failed > 0 ? 1 : 0;
