// Run with Node and Chrome: node internal/page/test/browser-tabs.js [screenshot directory]
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { launch, until } from './chrome.js';

const shots = process.argv[2];
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-tabs-'));
const program = path.join(work, process.platform === 'win32' ? 'stiggle.exe' : 'stiggle');
const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !name.startsWith('STIGGLE_')));
let server, browser, base;
// Each start has a new database, so the server has no data.
let starts = 0;
async function start(address) {
  server = spawn(program, ['serve', '--addr', address, '--db', `${++starts}.db`], { cwd: work, env, stdio: ['ignore', 'pipe', 'inherit'] });
  const [line] = await once(server.stdout, 'data');
  base = String(line).match(/http:\/\/[\d.]+:\d+/)[0];
}
async function stop() {
  if (server?.exitCode !== null || server.signalCode !== null) return;
  const ended = once(server, 'exit');
  server.kill();
  await ended;
}
async function send(method, pathname, data) {
  const reply = await fetch(`${base}/api/tabs/${pathname}`, {
    method, body: data && JSON.stringify({ source: 'worker', ...data }),
  });
  assert.equal(reply.status, 200, await reply.text());
}

const put = (tab, value = 12) => send('PUT', `${tab}/reg/files`, { type: 'progress', value, total: 200 });
const remove = (tab) => send('DELETE', tab);
const cli = (...args) => execFileSync(program, args, { cwd: work, env: { ...env, STIGGLE_URL: base }, stdio: 'inherit' });
const current = '#Strip a[aria-current="page"]';
const links = '#Strip a';

function selected(page, name) {
  const hash = JSON.stringify('#' + encodeURIComponent(name));
  return until(`${name} is selected`, () => page.evaluate(
    `location.hash === ${hash} && document.querySelector('${current}')?.hash === ${hash}`,
  ));
}

const openGroup = (page, name) => until(`group ${name} is open`, () => page.evaluate(
  `location.hash === '#${name}/' && document.querySelector('${current}')?.hash === '#${name}/'`));

async function press(page, key, code) {
  for (const type of ['rawKeyDown', 'keyUp']) {
    await page.call('Input.dispatchKeyEvent', { type, key, code: key, windowsVirtualKeyCode: code });
  }
}

async function addresses() {
  await put('a', 10);
  cli('use', 'a.b');
  cli('progress', 'files', '40/200');
  await put('solo');
  const page = await browser.open(`${base}/#a`);
  await selected(page, 'a');
  assert.match(await page.evaluate("document.querySelector('#Registers').innerText"), /10\s*\/\s*200/);
  assert.deepEqual(await page.evaluate(`[...document.querySelectorAll('${links}')].map(a => [a.textContent, a.hash, a.getAttribute('aria-current')])`), [
    ['a', '#a/', 'true'], ['solo', '#solo', null], ['all', '#a/', null], ['a', '#a', 'page'], ['b', '#a.b', null],
  ]);
  console.log('ok   T14: #a opens the exact tab and a is first in its group');

  await page.evaluate(`document.querySelector('${current}').focus()`);
  await press(page, 'Tab', 9);
  assert.deepEqual(await page.evaluate(`[document.activeElement.hash, getComputedStyle(document.activeElement).outlineStyle]`), ['#a.b', 'solid']);
  await press(page, 'Enter', 13);
  await selected(page, 'a.b');
  assert.match(await page.evaluate("document.querySelector('#Registers').innerText"), /40\s*\/\s*200/);
  await page.evaluate('history.back()');
  await selected(page, 'a');
  await page.evaluate('history.forward()');
  await selected(page, 'a.b');
  const { nodes } = await page.call('Accessibility.getFullAXTree');
  assert.ok(nodes.some(({ role, name }) => role?.value === 'link' && name?.value === 'b'));
  console.log('ok   T2: stiggle use a.b, keyboard links, Chrome accessibility tree, Back and Forward');

  await page.evaluate(`location.hash = '#a/'`);
  await openGroup(page, 'a');
  await page.evaluate(`location.hash = '#a'`);
  await selected(page, 'a');
  await page.evaluate(`location.hash = '#a.b.c'`);
  await until('an unknown address has a notice', () => page.evaluate(
    `location.hash === '#a.b.c' && document.querySelector('[role=status].strip-status').textContent === 'Tab or group not found'`,
  ));
  assert.equal(await page.evaluate(`document.querySelector('${current}').hash`), '#a');
  await put('a.b.c');
  await selected(page, 'a.b.c');
  assert.equal(await page.evaluate(`document.querySelector('${current}').textContent`), 'b.c');

  await page.evaluate(`location.hash = '#%E0%A4'`);
  await until('a malformed address has a notice', () => page.evaluate(`document.querySelector('.strip-status').textContent === 'Invalid address'`));
  assert.equal(await page.evaluate(`document.querySelector('${current}').hash`), '#a.b.c');
  await page.evaluate(`location.hash = '#A'`);
  await until('an uppercase address stays unresolved', () => page.evaluate(
    `location.hash === '#A' && document.querySelector('.strip-status').textContent === 'Tab or group not found'`,
  ));

  await page.evaluate(`location.hash = '#jobs/'`);
  await until('the group has a notice', () => page.evaluate(`document.querySelector('.strip-status').textContent === 'Tab or group not found'`));
  await put('jobs.second');
  await openGroup(page, 'jobs');
  await page.evaluate(`location.hash = '#jobs.second'`);
  await selected(page, 'jobs.second');
  const visits = await page.evaluate('history.length');
  assert.equal(await page.evaluate(`document.querySelector('.strip-status').textContent`), '');
  assert.equal(await page.evaluate(`[...document.querySelectorAll('.strip-group')].map((a) => a.ariaLabel).join()`), 'a, group,jobs, group');
  await page.evaluate(`window.kept = document.querySelector('${current}'); kept.focus()`);
  await put('jobs.first');
  await until('the new earlier tab appears', () => page.evaluate(`[...document.querySelectorAll('${links}')].some(a => a.hash === '#jobs.first')`));
  assert.deepEqual(await page.evaluate(`[location.hash, document.activeElement === kept, document.querySelector('${current}') === kept]`),
    ['#jobs.second', true, true]);
  await remove('jobs.second');
  await selected(page, 'jobs.first');
  assert.equal(await page.evaluate('history.length'), visits, 'only the user makes entries for Back');
  assert.equal(await page.evaluate('document.activeElement.hash'), '#jobs.first');
  await remove('jobs.first');
  await selected(page, 'solo');
  assert.equal(await page.evaluate(`[...document.querySelectorAll('${links}')].some(a => a.hash === '#jobs/')`), false);
  assert.equal(await page.evaluate(`document.querySelector('.strip-detail .strip-row').hidden`), true);
  await remove('solo');
  await remove('a');
  await remove('a.b');
  await remove('a.b.c');
  await until('deleting the last tab clears the selection', () => page.evaluate(`location.hash === '' && !document.querySelector('#Empty').hidden`));
  assert.deepEqual(page.problems, []);
  console.log('ok   group addresses, late tabs, malformed addresses, live additions, removal and focus');
}

// The address of a tab must not move the focus to a part of the page.
async function sameNames() {
  const names = await (async () => {
    await put('first');
    const page = await browser.open(`${base}/#first`);
    await selected(page, 'first');
    const ids = await page.evaluate(`[...document.querySelectorAll('[id]')].map((part) => part.id)`);
    assert.ok(ids.length >= 7);
    for (const name of ids.map((id) => id.toLowerCase())) {
      await put(name);
      await until(`${name} shows`, () => page.evaluate(`!!document.querySelector('a[href="#${name}"]')`));
      await page.evaluate(`document.querySelector('a[href="#${name}"]').focus()`);
      await press(page, 'Enter', 13);
      await selected(page, name);
      assert.equal(await page.evaluate('document.activeElement.hash'), `#${name}`);
    }
    return ids.map((id) => id.toLowerCase());
  })();
  for (const name of ['first', ...names]) await remove(name);
  console.log('ok   a tab with the name of a part of the page keeps the focus');
}

// The server lost its data. The writers come back one at a time.
async function restart() {
  await put('g.one');
  await put('g.two');
  const page = await browser.open(`${base}/#g.two`);
  await selected(page, 'g.two');
  await stop();
  await start(base.slice('http://'.length));
  await until('the page is live and has no tabs', () => page.evaluate(`!document.querySelector('#Empty').hidden`));
  assert.equal(await page.evaluate('location.hash'), '#g.two');
  await put('a');
  await until('the page shows a and a notice', () => page.evaluate(
    `!!document.querySelector('${current}') && document.querySelector('.strip-status').textContent === 'Tab or group not found'`));
  assert.equal(await page.evaluate('location.hash'), '#g.two');
  await put('g.two');
  await selected(page, 'g.two');
  assert.equal(await page.evaluate(`document.querySelector('.strip-status').textContent`), '');
  await stop();
  await until('the page is not live', () => page.evaluate(`document.body.classList.contains('old')`));
  await page.evaluate(`location.hash = '#other'`);
  await new Promise((resolve) => setTimeout(resolve, 300));
  assert.deepEqual(await page.evaluate(`[location.hash, document.querySelector('.strip-status').textContent]`), ['#other', '']);
  await start(base.slice('http://'.length));
  console.log('ok   after a restart the page waits for its tab, and says so only while it is live');
}

async function scale() {
  await put('docs');
  await put('workers');
  await put('workers.linux', 40);
  const long = 'workers.zz-' + 'release-candidate-'.repeat(3).slice(0, 53).replace(/-$/, 'x');
  assert.equal(long.length, 64);
  await send('POST', 'workers.linux/log', { text: 'Compiled the first batch' });
  const page = await browser.open(`${base}/#workers.linux`);
  await selected(page, 'workers.linux');

  const height = await page.evaluate("document.querySelector('header').getBoundingClientRect().height");
  const extras = Array.from({ length: 97 }, (_, i) => {
    const n = String(Math.floor(i / 2) + 1).padStart(2, '0');
    return i === 96 ? long : (i % 2 ? `workers.job-${n}` : `agent-${n}`);
  });
  let count = 3;
  for (const total of [3, 30, 100]) {
    for (; count < total; count++) await put(extras[count - 3]);
    const linkCount = total + 2; // The links of the group are in addition to the tabs.
    await until(`${total} tabs show`, () => page.evaluate(`document.querySelectorAll('${links}').length === ${linkCount}`));
    assert.equal(await page.evaluate("document.querySelector('header').getBoundingClientRect().height"), height);
    assert.equal(await page.evaluate('location.hash'), '#workers.linux');
    await allCurrentVisible(page);

    if (total === 100) {
      const row = `document.querySelector('.strip-row')`;
      await page.evaluate(`${row}.querySelector('a[href="#agent-25"]').focus()`);
      const place = await page.evaluate(`${row}.scrollLeft`);
      assert.ok(place > 0);
      await remove('agent-48');
      await until('99 tabs', () => page.evaluate(`document.querySelectorAll('${links}').length === ${linkCount - 1}`));
      assert.equal(await page.evaluate(`${row}.scrollLeft`), place, 'an update keeps the place in the strip');
      await put('agent-48');
      await until('100 tabs', () => page.evaluate(`document.querySelectorAll('${links}').length === ${linkCount}`));
      assert.equal(await page.evaluate(`${row}.scrollLeft`), place);

      await send('POST', `${long}/log`, { text: 'Checked the release archives' });
      await page.evaluate(`location.hash = '#${long}'`);
      await selected(page, long);
      await allCurrentVisible(page);
      assert.equal(await page.evaluate(`document.querySelector('${current}').textContent`), long.slice('workers.'.length));
    }

    if (shots) {
      mkdirSync(shots, { recursive: true });
      for (const theme of ['dark', 'light']) {
        await page.theme(theme);
        const background = theme === 'dark' ? 'rgb(10, 16, 23)' : 'rgb(244, 232, 199)';
        await until(`${theme} theme applies`, () => page.evaluate(`getComputedStyle(document.body).backgroundColor === '${background}'`));
        writeFileSync(path.join(shots, `tabs-${total}-${theme}.png`), await page.screenshot());
      }
    }
  }

  await page.call('Emulation.setDeviceMetricsOverride', { width: 320, height: 680, deviceScaleFactor: 1, mobile: false });
  await allCurrentVisible(page);
  assert.equal(await page.evaluate('document.documentElement.scrollWidth'), 320);
  assert.deepEqual(page.problems, []);
  console.log('ok   3, 30 and 100 tabs keep the layout and selection at desktop and narrow widths');
}

function allCurrentVisible(page) {
  return until('the current links are visible', () => page.evaluate(`[...document.querySelectorAll('#Strip [aria-current]')].every(link => {
    const row = link.parentElement.getBoundingClientRect();
    const box = link.getBoundingClientRect();
    return box.left >= row.left - 1 && box.right <= row.right + 1;
  })`));
}

try {
  execFileSync('go', ['build', '-o', program, '.'], { cwd: path.join(import.meta.dirname, '../../..'), stdio: 'inherit' });
  await start('127.0.0.1:0');
  browser = await launch();
  await addresses();
  await browser.closePages();
  await sameNames();
  await browser.closePages();
  await restart();
  await browser.closePages();
  await scale();
} finally {
  try {
    if (browser) await browser.close();
  } finally {
    await stop();
    rmSync(work, { recursive: true, force: true });
  }
}
