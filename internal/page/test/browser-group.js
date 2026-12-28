// The group view in a real Chrome with a Stiggle server on its own port.
//
//   node internal/page/test/browser-group.js [directory for screenshots]
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { launch, sleep, until } from './chrome.js';

const shots = process.argv[2];
if (shots) mkdirSync(shots, { recursive: true });
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-group-'));
const program = path.join(work, process.platform === 'win32' ? 'stiggle.exe' : 'stiggle');
const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !name.startsWith('STIGGLE_')));
let server;
let base;
let browser;
let starts = 0;

// Each start has a new database, so the server has no data.
async function start(address) {
  server = spawn(program, ['serve', '--addr', address, '--db', `${++starts}.db`], { cwd: work, env, stdio: ['ignore', 'pipe', 'inherit'] });
  const [line] = await once(server.stdout, 'data');
  base = String(line).match(/http:\/\/[\d.]+:\d+/)[0];
}
async function stop() {
  if (!server || server.exitCode !== null || server.signalCode !== null) return;
  const ended = once(server, 'exit');
  server.kill();
  await ended;
}
async function send(method, where, body) {
  const reply = await fetch(`${base}/api/tabs/${where}`, { method, body: body && JSON.stringify({ source: 'build', ...body }) });
  assert.equal(reply.status, 200, await reply.clone().text());
}
const put = (where, body) => send('PUT', where.replace(/\/(?=[^/]*$)/, '/reg/'), body);
const count = (where, set = 1, size) => put(where, { type: 'counter', set, size });
const log = (tab, text) => send('POST', `${tab}/log`, { text });

async function open(address, { ready = `document.querySelectorAll('.group-pane').length > 0`, ...options } = {}) {
  const page = await browser.open(`${base}/#${address}`, options);
  await until('the page shows values', () => page.evaluate(`document.getElementById('Connection').hidden && ${ready}`));
  return page;
}
const clean = (page) => assert.deepEqual(page.problems, []);
const resize = async (page, width, height) => {
  await page.call('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile: false });
  await frames(page);
};
const frames = (page) => page.evaluate('new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))).then(() => 0)');
const go = (page, address) => page.evaluate(`location.hash = '#${address}'; 0`);
async function press(page, key, code) {
  for (const type of ['rawKeyDown', 'keyUp']) {
    await page.call('Input.dispatchKeyEvent', { type, key, code: key, windowsVirtualKeyCode: code, ...(code === 13 && type !== 'keyUp' ? { type: 'keyDown', text: '\r' } : {}) });
  }
}

const HEADINGS = `[...document.querySelectorAll('.group-pane h2 a')].map((link) => link.textContent)`;
const headings = (page, want) => until(`the panes ${want}`, async () => (await page.evaluate(HEADINGS)).join() === want);
// What the user sees: the address, the current links, and the parts.
const seen = (page) => page.evaluate(`({
  address: location.hash,
  current: [...document.querySelectorAll('#Strip [aria-current]')].map((link) => link.textContent).join(),
  notice: document.querySelector('.strip-status').textContent,
  shows: ['Registers', 'Log', 'Tools', 'Group', 'Empty'].filter((id) => document.getElementById(id).checkVisibility()).join(),
})`);
const become = async (page, want) => {
  let got;
  await until('the view', async () => JSON.stringify(got = await seen(page)) === JSON.stringify(want)).catch(() => assert.deepEqual(got, want));
};
const group = (address, name, notice = '') => ({ address, current: `${name},all`, notice, shows: 'Group' });
const TAB = 'Registers,Log,Tools';

// Each pane as [name, the place of each cell in quarters of a set of cells].
const places = `[...document.querySelectorAll('.group-pane, #Registers')].filter((pane) => pane.checkVisibility()).map((pane) => {
  const grid = pane.querySelector('.register-grid');
  const box = grid.getBoundingClientRect();
  const rows = 4 * getComputedStyle(pane).getPropertyValue('--register-sets');
  const round = (n) => Math.round(n * 50) / 50;
  return [pane.querySelector('h2')?.textContent ?? '', [...grid.children].map((cell) => {
    const { left, top, width, height } = cell.getBoundingClientRect();
    return [cell.querySelector('.name').textContent, ...[(left - box.left) / box.width * 4, (top - box.top) / box.height * rows,
      width / box.width * 4, height / box.height * rows].map(round)].join(' ');
  })];
})`;
const boxes = `Object.fromEntries([...document.querySelectorAll('.group-pane')].map((pane) => {
  const { left, top, width, height } = pane.getBoundingClientRect();
  return [pane.querySelector('h2').textContent, [left, top, width, height].map(Math.round)];
}))`;

const now = Date.now();
const at = (time, ms) => new Date(time + ms).toISOString();
// withTabs replaces the state of the server. tabs(time) gives { name: registers }.
const withTabs = (tabs, { sources = () => [] } = {}) => ({ url, body }) => {
  if (!url.endsWith('/api/state')) return;
  const state = JSON.parse(body);
  const time = Date.parse(state.server_time);
  state.tabs = Object.entries(tabs(time)).map(([name, registers]) => ({
    name,
    log: [],
    sources: sources(time),
    registers: registers.map((register, i) => ({ source: 'build', updated: at(time, 0), size: null, order: i + 1, ...register })),
  })).sort((a, b) => (a.name < b.name ? -1 : 1));
  return { body: JSON.stringify(state) };
};

// Four tabs with different sizes. Three tests use them.
const sizes = { mixed: ['small', 'wide', 'large', 'medium', 'wide', 'small', 'small'], few: Array(3), many: Array(21), half: ['wide'] };
async function fillSizes() {
  for (const [tab, list] of Object.entries(sizes)) for (const [i, size] of [...list].entries()) await count(`lay.${tab}/r${i}`, i, size);
}

const tests = {
  async 'T30: the panes of all tabs in the group with their names, and no logs'() {
    await count('a/total', 12);
    await count('a.b/files', 40, 'wide');
    await count('a.b/rows', 7);
    await count('a.c.d/files', 9);
    await count('ab/other');
    for (const tab of ['a', 'a.b', 'a.c.d']) await log(tab, `A line of ${tab}`);
    await log('a.empty', 'Only a line');
    const page = await open('a/');
    await headings(page, 'a,b,c.d,empty');
    await become(page, group('#a/', 'a'));
    assert.deepEqual((await page.evaluate(places)).map(([name, cells]) => [name, cells.map((cell) => cell.split(' ')[0]).join()]),
      [['a', 'total'], ['b', 'files,rows'], ['c.d', 'files'], ['empty', '']]);
    assert.equal(await page.evaluate(`document.body.innerText.includes('A line') || document.body.innerText.includes('Only a line')`), false);
    assert.equal(await page.evaluate(`getComputedStyle(document.querySelector('.group-pane:last-child .register-grid'), '::before').content`), '"No registers"');
    assert.deepEqual(await page.evaluate(`[...document.querySelectorAll('#Strip a:not([href="#solo"])')].map((a) => [a.textContent, a.hash, a.ariaLabel, a.getAttribute('aria-current')].join(' '))`), [
      'a #a/ a, group true', 'ab #ab ab ', 'all #a/ all tabs of a page', 'a #a a ', 'b #a.b b ', 'c.d #a.c.d c.d ', 'empty #a.empty empty ',
    ]);
    clean(page);
  },

  async 'T27: a pane of the group has the same layout as its tab, at each window size'() {
    await fillSizes();
    const page = await open('lay/');
    const want = {};
    for (const tab of Object.keys(sizes)) {
      await go(page, `lay.${tab}`);
      await until(tab, () => page.evaluate(`document.querySelectorAll('#Registers .cell').length === ${sizes[tab].length}`));
      [[, want[tab]]] = await page.evaluate(places);
    }
    await go(page, 'lay/');
    await headings(page, 'few,half,many,mixed');
    for (const [width, height, columns] of [[1440, 900, 2], [900, 740, 2], [700, 500, 1], [390, 844, 1]]) {
      await resize(page, width, height);
      assert.deepEqual(Object.fromEntries(await page.evaluate(places)), Object.fromEntries(Object.entries(want).sort()), `${width} × ${height}`);
      const { x, rows, least } = await page.evaluate(`(() => {
        const root = document.getElementById('Group');
        const cells = [...root.querySelectorAll('.cell')].map((cell) => cell.getBoundingClientRect());
        return { x: root.scrollWidth - root.clientWidth, rows: new Set([...document.querySelectorAll('.group-pane')].map((pane) => pane.getBoundingClientRect().left)).size,
          least: [Math.min(...cells.map((cell) => cell.width)), Math.min(...cells.map((cell) => cell.height))].map(Math.round) };
      })()`);
      assert.deepEqual([x, rows], [0, columns], `${width} pixels`);
      assert.ok(least[0] >= 92 && least[1] >= 120, `cells of ${least}`);
    }
    clean(page);
  },

  async 'the panes fill the window, with no overlap and no hole before the last one'() {
    const names = ['one', 'two', 'three', 'four', 'five', 'six', 'seven'];
    const page = await open('fill/', { rewrite: withTabs(() => Object.fromEntries(names.map((name, i) => [`fill.t${i + 1}`,
      Array.from({ length: i === 1 ? 40 : i }, (_, n) => ({ name: `r${n}`, type: 'counter', value: { value: n } }))]))) });
    await resize(page, 1440, 900);
    const at1440 = await page.evaluate(boxes);
    const list = Object.values(at1440);
    const wide = (1440 - 2 * 5) / 3; // With a line between the columns.
    assert.ok(list.every(([, , width]) => Math.abs(width - wide) < 1), JSON.stringify(at1440));
    for (const [i, a] of list.entries()) for (const b of list.slice(i + 1)) {
      assert.ok(a[0] + a[2] <= b[0] || b[0] + b[2] <= a[0] || a[1] + a[3] <= b[1] + 1 || b[1] + b[3] <= a[1] + 1, `${a} and ${b}`);
    }
    // Forty registers use three sets, thus three rows. The next panes are beside them.
    assert.deepEqual(list.map(([left]) => Math.round(left / (wide + 5))), [0, 1, 2, 0, 2, 0, 2]);
    assert.ok(at1440.t2[3] >= 3 * 480, 'a tab with many registers shows all of them');
    // Two tabs with few registers share all of the window.
    const two = await open('two/', { rewrite: withTabs(() => ({ 'two.a': [{ name: 'x', type: 'counter', value: { value: 1 } }], 'two.b': [] })) });
    await resize(two, 1440, 900);
    const { a, b } = await two.evaluate(boxes);
    const [top, height] = await two.evaluate(`[document.getElementById('Group').getBoundingClientRect().top, document.getElementById('Group').clientHeight]`);
    assert.deepEqual([a, b], [[0, Math.round(top), 718, height], [723, Math.round(top), 718, height]]);
    clean(page);
    clean(two);
  },

  async 'the addresses: a tab with the name of the group, a tab that comes later, links and Back'() {
    await count('n/x');
    await count('n.b/x');
    const page = await open('n/');
    await become(page, group('#n/', 'n'));
    await go(page, 'n');
    await become(page, { address: '#n', current: 'n,n', notice: '', shows: TAB });
    await go(page, 'late');
    await count('late.one/x');
    await become(page, group('#late', 'late'));
    await count('late/x');
    await become(page, { address: '#late', current: 'late,late', notice: '', shows: TAB });

    await go(page, 'n/');
    await become(page, group('#n/', 'n'));
    const visits = await page.evaluate('history.length');
    // Decision 55: the group is open, so its two links change nothing.
    await page.evaluate(`document.querySelectorAll('#Strip a[href="#n/"]').forEach((link) => link.click()); 0`);
    assert.equal(await page.evaluate('history.length'), visits);
    await page.evaluate(`[...document.querySelectorAll('.group-pane h2 a')].at(-1).focus(); 0`);
    await press(page, 'Enter', 13);
    await become(page, { address: '#n.b', current: 'n,b', notice: '', shows: TAB });
    assert.equal(await page.evaluate('history.length'), visits + 1);
    await page.evaluate('history.back()');
    await become(page, group('#n/', 'n'));
    clean(page);
  },

  async 'tabs come and go: the other panes keep their elements, and the last one closes the group'() {
    for (const tab of ['zoo.b', 'zoo.d']) await count(`${tab}/x`);
    const page = await open('zoo/');
    await headings(page, 'b,d');
    const visits = await page.evaluate('history.length');
    await page.evaluate(`window.kept = [...document.querySelectorAll('.group-pane, .group-pane .cell')]; 0`);
    await count('zoo.c/x');
    await headings(page, 'b,c,d');
    await count('zoo/x');
    await headings(page, 'zoo,b,c,d');
    await count('zoo.d/x', 7);
    await until('the new value', () => page.evaluate(`document.querySelector('.group-pane:last-child .value').textContent === '7'`));
    assert.ok(await page.evaluate(`kept.every((part) => part.isConnected)`));
    for (const [gone, left] of [['zoo.b', 'zoo,c,d'], ['zoo.c', 'zoo,d']]) {
      await send('DELETE', gone);
      await headings(page, left);
    }
    await become(page, group('#zoo/', 'zoo'));
    await send('DELETE', 'zoo.d'); // Tab "zoo" is not a group.
    await become(page, { address: '#zoo', current: 'zoo', notice: '', shows: TAB });
    await count('zoo.e/x');
    await go(page, 'zoo/');
    await send('DELETE', 'zoo');
    await headings(page, 'e');
    await send('DELETE', 'zoo.e');
    await become(page, { address: '#solo', current: 'solo', notice: '', shows: TAB }); // The last name before it.
    assert.equal(await page.evaluate('history.length'), visits + 1, 'only the user makes entries for Back');
    clean(page);
  },

  async 'the view does not move when a tab comes above it, and Back finds the place again'() {
    for (const tab of ['b', 'c', 'd', 'e', 'f', 'g']) for (let i = 0; i < 9; i++) await count(`long.${tab}/r${i}`);
    const page = await open('long/');
    const top = (name) => page.evaluate(`Math.round([...document.querySelectorAll('.group-pane')].find((pane) => pane.querySelector('h2').textContent === '${name}').getBoundingClientRect().top)`);
    await resize(page, 390, 844);
    await page.evaluate(`document.getElementById('Group').scrollTop = 1200; 0`);
    await frames(page);
    const before = await top('e');
    assert.ok(before > 34 && before < 844, `${before}`);
    await count('long.a/x');
    await headings(page, 'a,b,c,d,e,f,g');
    await frames(page);
    assert.equal(await top('e'), before);
    // The heading stays in view while its pane is there.
    assert.equal(await top('d') < 0 && await page.evaluate(`Math.round(document.querySelector('.group-pane:nth-child(4) h2').getBoundingClientRect().top - document.getElementById('Group').getBoundingClientRect().top)`), 0);
    await go(page, 'long.e');
    await until('the tab', () => page.evaluate(`document.querySelectorAll('#Registers .cell').length === 9`));
    await page.evaluate('history.back()');
    await headings(page, 'a,b,c,d,e,f,g');
    await frames(page);
    assert.equal(await top('e'), before);
    clean(page);
  },

  async 'a removal acts on the tab of its pane, and asks with the name of the tab on a touch screen'() {
    for (const tab of ['cut.a', 'cut.b', 'cut.c']) for (const name of ['files', 'rows']) await count(`${tab}/${name}`);
    const page = await open('cut/');
    const files = async () => (await (await fetch(`${base}/api/state`)).json()).tabs.filter(({ name }) => name.startsWith('cut.'))
      .map(({ name, registers }) => `${name}:${registers.map((register) => register.name)}`).join(' ');
    const cross = (i) => `document.querySelectorAll('.group-pane')[${i}].querySelector('.remove[aria-label="Remove files"]')`;
    await page.evaluate(`${cross(1)}.click()`);
    await until('one register goes', async () => await files() === 'cut.a:files,rows cut.b:rows cut.c:files,rows');
    await until('the page shows it', () => page.evaluate(`document.querySelectorAll('.cell').length === 5`));
    await page.call('Emulation.setTouchEmulationEnabled', { enabled: true });
    await page.call('Emulation.setEmulatedMedia', { features: [{ name: 'hover', value: 'none' }] });
    if (await page.evaluate(`matchMedia('(hover: none)').matches`)) {
      await page.evaluate(`${cross(2)}.click()`);
      await until('the question', () => page.evaluate(`document.querySelector('wa-dialog').open`));
      assert.equal(await page.evaluate(`document.querySelector('wa-dialog').label`), 'Remove files from cut.c?');
      await page.evaluate(`[...document.querySelectorAll('wa-dialog wa-button')].find((b) => b.textContent === 'Remove').click()`);
      await until('the other goes', async () => await files() === 'cut.a:files,rows cut.b:rows cut.c:rows');
    } else console.log('    this Chrome has no touch screen, so there was no question');
    // The last register goes, but its tab stays.
    await until('one register', () => page.evaluate(`document.querySelectorAll('.group-pane')[1].querySelectorAll('.cell').length === 1`));
    await send('DELETE', 'cut.b/reg/rows');
    await until('no registers', () => page.evaluate(`document.querySelectorAll('.group-pane')[1].querySelectorAll('.cell').length === 0`));
    await headings(page, 'a,b,c');
    clean(page);
  },

  async 'stale marks, clocks, badges and the title change in all panes, with one timer'() {
    const timer = (time, ms) => ({ name: 'build', type: 'timer', value: { running: true, started: at(time, ms), elapsed_ms: 0 } });
    const rewrite = withTabs((time) => ({
      'job.a': [timer(time, -60_000), { name: 'deadline', type: 'countdown', value: { deadline: at(time, 90_300) } }],
      'job.b': [timer(time, -120_400)],
      // No clock draws this pane, and no event.
      'job.c': [{ name: 'old', type: 'counter', value: { value: 1 }, source: 'quiet', updated: at(time, -597_000) }, { name: 'ask', type: 'status', value: { state: 'blocked', text: '' } }, { name: 'fault', type: 'status', value: { state: 'error', text: '' } }],
      'job.d': [],
    }), { sources: (time) => [{ name: 'build', last_seen: at(time, 0), ended: false }, { name: 'quiet', last_seen: at(time, -597_000), ended: false }] });
    const page = await open('job/', { rewrite });
    assert.equal(await page.evaluate('document.title'), '(1) Stiggle');
    const clocks = `[...document.querySelectorAll('.clock .value')].map((part) => part.textContent)`;
    const [first] = await page.evaluate(clocks);
    await until('the clocks count', async () => (await page.evaluate(clocks))[0] !== first);
    assert.equal(await page.evaluate(`document.querySelectorAll('.group-pane .stale').length`), 0);
    await until('the mark, the age and the number', () => page.evaluate(`document.querySelector('.group-pane:nth-child(3) .stale .age')?.textContent === '10 min ago' &&
      document.querySelector('#Strip a[href="#job.c"]').ariaLabel === 'c, 1 blocked, 1 error, 1 stale' && document.querySelector('#Strip a[href="#job/"]').ariaLabel === 'job, group, 1 blocked, 1 error, 1 stale'`), 9000);
    // One plan: the drawing of each second, the two phases of the clocks and the age.
    const plans = `new Promise((resolve) => {
      const real = window.setTimeout;
      let count = 0;
      window.setTimeout = (...all) => { count++; return real(...all); };
      real(() => { window.setTimeout = real; resolve(count); }, 3000);
    })`;
    const inGroup = await page.evaluate(plans);
    assert.ok(inGroup <= 36, `${inGroup} timers in 3 seconds`);
    await go(page, 'job.d'); // It has nothing that the time changes.
    await until('the tab', () => page.evaluate(`document.querySelectorAll('.group-pane').length === 0`));
    const inTab = await page.evaluate(plans);
    assert.ok(inTab <= 8, `${inTab} timers in 3 seconds after the panes went away`);
    console.log(`    ${inGroup} timers in 3 seconds with 3 clocks and an age, ${inTab} after the group`);
    clean(page);
  },

  async 'a group that opens again and again leaves nothing in the memory'() {
    await fillSizes();
    const page = await open('lay/');
    const nodes = async () => {
      await page.call('HeapProfiler.collectGarbage');
      return (await page.call('Memory.getDOMCounters')).nodes;
    };
    const turn = async () => {
      await go(page, 'solo');
      await until('the tab', () => page.evaluate(`document.querySelectorAll('.group-pane').length === 0 && document.querySelectorAll('#Registers .cell').length === 1`));
      await go(page, 'lay/');
      await until('the group', () => page.evaluate(`document.querySelectorAll('.group-pane').length === 4`));
    };
    for (let i = 0; i < 3; i++) await turn();
    const before = await nodes();
    for (let i = 0; i < 12; i++) await turn();
    const after = await nodes();
    console.log(`    ${before} nodes, then ${after}`);
    assert.ok(after < before * 1.5, `${before} nodes became ${after}`);
    clean(page);
  },

  async 'the keyboard and a screen reader go from pane to pane, and a cut text opens'() {
    const long = 'Read all of this text in the open cell. '.repeat(12).trim();
    const rewrite = withTabs(() => ({
      'key.a': [{ name: 'one', type: 'counter', value: { value: 1 } }, { name: 'note', type: 'text', value: { value: long } }],
      'key.b': [], 'key.c': [{ name: 'two', type: 'text', value: { value: long } }],
    }));
    const page = await open('key/', { rewrite });
    const { nodes } = await page.call('Accessibility.getFullAXTree');
    const byId = new Map(nodes.map((node) => [node.nodeId, node]));
    const read = (node) => [...(['heading', 'listitem'].includes(node.role?.value) ? [`${node.role.value} ${text(node)}`] : []), ...(node.childIds ?? []).flatMap((id) => read(byId.get(id)))];
    const text = (node) => (node.role?.value === 'StaticText' ? node.name.value : (node.childIds ?? []).map((id) => text(byId.get(id))).find(Boolean));
    const region = nodes.find(({ role, name }) => role?.value === 'region' && name?.value === 'Registers of all tabs in the group');
    assert.deepEqual(read(region), ['heading a', 'listitem one', 'listitem note', 'heading b', 'heading c', 'listitem two']);
    assert.equal(await page.evaluate(`document.querySelectorAll('#Group [aria-live]').length`), 0);

    await page.evaluate(`document.querySelector('.group-pane h2 a').focus(); 0`);
    const order = [];
    for (let i = 0; i < 8; i++) {
      order.push(await page.evaluate(`[document.activeElement.className || document.activeElement.localName, document.activeElement.closest('.cell')?.querySelector('.name').textContent ?? document.activeElement.textContent].join(' ')`));
      await press(page, 'Tab', 9);
    }
    assert.deepEqual(order, ['a a', 'remove one', 'cell text note', 'remove note', 'a b', 'a c', 'cell text two', 'remove two']);

    await resize(page, 390, 500);
    for (const name of ['note', 'two']) {
      const [all, visible] = await page.evaluate(`(async () => {
        const cell = [...document.querySelectorAll('.cell')].find((cell) => cell.querySelector('.name').textContent === '${name}');
        cell.focus();
        await new Promise((resolve) => setTimeout(resolve, 1200)); // An update must not close it.
        const card = cell.firstChild.getBoundingClientRect();
        const value = cell.querySelector('.value');
        const heading = cell.closest('.group-pane').querySelector('h2').getBoundingClientRect();
        const top = document.elementFromPoint(card.left + 20, card.top + 6);
        return [document.activeElement === cell && value.scrollHeight <= value.clientHeight + 1 && value.getBoundingClientRect().bottom <= card.bottom,
          card.top >= heading.bottom - 1 && cell.contains(top)];
      })()`);
      assert.deepEqual([all, visible], [true, true], name);
    }
    await press(page, 'Escape', 27);
    await until('the closed cell can open again', () => page.evaluate(`document.activeElement === document.body && document.querySelectorAll('.cell[tabindex]').length === 2`));
    // The text becomes short while its cell is open.
    await page.evaluate(`document.querySelector('.group-pane:last-child .cell').focus(); 0`);
    await put('key.c/two', { type: 'text', value: 'Short' });
    await until('the short text', () => page.evaluate(`document.activeElement.querySelector('.value')?.textContent === 'Short'`));
    await sleep(300);
    await press(page, 'Escape', 27);
    await until('the cell has nothing to open', () => page.evaluate(`document.querySelectorAll('.cell[tabindex]').length === 1`));
    clean(page);
  },

  async 'a text that the edge of its cell cuts also opens'() {
    const text = 'Select a schema for the report. '.repeat(11).trim();
    const page = await open('cut/', { rewrite: withTabs(() => Object.fromEntries(['cut.a', 'cut.b'].map((name) => [name, ['large', 'large', 'medium', 'small']
      .map((size, i) => ({ name: `r${i}`, type: 'status', value: { state: 'blocked', text }, size }))]))) });
    let cuts = 0;
    for (let height = 520; height <= 900; height += 20) {
      await resize(page, 1450, height);
      await sleep(150);
      const cells = await page.evaluate(`[...document.querySelectorAll('.cell')].map((cell) => {
        const card = cell.firstChild;
        return [cell.querySelector('.note').getBoundingClientRect().bottom > card.getBoundingClientRect().bottom + 5, cell.tabIndex === 0];
      })`);
      cuts += cells.filter(([cut]) => cut).length;
      assert.ok(cells.every(([cut, opens]) => !cut || opens), `${height} pixels: ${JSON.stringify(cells)}`);
    }
    assert.ok(cuts > 0, 'the test has such a text');
    clean(page);
  },

  async 'a tab that opens from its heading keeps the keyboard at its place'() {
    await count('focus.a/x');
    await count('focus.b/x');
    const page = await open('focus/');
    await page.evaluate(`[...document.querySelectorAll('.group-pane h2 a')][1].focus(); 0`);
    await press(page, 'Enter', 13);
    await become(page, { address: '#focus.b', current: 'focus,b', notice: '', shows: TAB });
    assert.deepEqual(await page.evaluate(`[document.activeElement.textContent, document.activeElement.getAttribute('aria-current')]`), ['b', 'page']);
    clean(page);
  },

  async 'all text is 12 pixels or more on a phone and in a usual window'() {
    const page = await open('pipeline/', { rewrite: example(12) });
    for (const [width, height] of [[390, 844], [1440, 900]]) {
      await resize(page, width, height);
      assert.deepEqual(await page.evaluate(`[...document.querySelectorAll('#Group .cell *, #Group h2 a')]
        .filter((part) => [...part.childNodes].some((node) => node.nodeType === Node.TEXT_NODE && node.data))
        .map((part) => [part.textContent, parseFloat(getComputedStyle(part).fontSize)]).filter(([, size]) => size < 12)`), [], `${width} pixels`);
    }
    clean(page);
  },

  async 'a fault in one pane shows in that pane, and the others continue'() {
    const bad = { toString: 1, valueOf: 1 }; // It cannot become text.
        for (const tab of ['bad.a', 'bad.b', 'bad.c', 'bad.d']) await count(`${tab}/x`);
    const rewrite = ({ url, body }) => {
      if (!url.endsWith('/api/state')) return;
      const state = JSON.parse(body);
      const { registers } = state.tabs.find(({ name }) => name === 'bad.b');
      Object.assign(registers[0], { type: 'status', value: { state: 'ok', text: bad } });
      // The number shows, and then the line has the fault.
      state.tabs.find(({ name }) => name === 'bad.d').registers[0].samples = [[bad, 1], [bad, 2]];
      return { body: JSON.stringify(state) };
    };
    const page = await open('bad/', { rewrite });
    const faults = `[...document.querySelectorAll('.group-pane')].map((pane) => pane.querySelector('.group-fault').checkVisibility())`;
    assert.deepEqual(await page.evaluate(faults), [false, true, false, true]);
    assert.equal(await page.evaluate(`document.getElementById('Connection').hidden && !document.body.classList.contains('old')`), true);
    for (const tab of ['bad.a', 'bad.c']) await count(`${tab}/x`, 55);
    await until('the others show new values', () => page.evaluate(`[...document.querySelectorAll('.counter .value')].map((part) => part.textContent).join() === '55,55,1'`));
    await sleep(1200); // The next drawing must not hide a fault that is still there.
    assert.deepEqual(await page.evaluate(faults), [false, true, false, true]);
    if (shots) writeFileSync(path.join(shots, 'group-fault.png'), await page.screenshot());
    await count('bad.b/x', 8);
    await count('bad.d/x', 8);
    await until('the panes are good again', async () => (await page.evaluate(faults)).join() === 'false,false,false,false');
    assert.ok(page.problems.length > 0 && page.problems.every((text) => text.includes('TypeError')), page.problems.join('\n'));
  },

  async 'only the pane with a change is drawn'() {
    await fillSizes();
    const page = await open('lay/');
    await sleep(1200);
    await page.evaluate(`{
      window.changed = new Set();
      const seen = new MutationObserver((list) => list.forEach(({ target }) => changed.add((target.closest ?? target.parentElement.closest).call(target.closest ? target : target.parentElement, '.group-pane').querySelector('h2').textContent)));
      seen.observe(document.getElementById('Group').firstChild, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['class', 'tabindex', 'data-size', 'points'] });
      window.reads = 0;
      const { get } = Object.getOwnPropertyDescriptor(Element.prototype, 'scrollWidth');
      Object.defineProperty(Element.prototype, 'scrollWidth', { get() { if (this.closest('#Group')) reads++; return get.call(this); } });
      0;
    }`);
    await sleep(2200);
    assert.equal(await page.evaluate('reads'), 0, 'nothing is measured while nothing changes');
    await count('lay.few/r0', 99);
    await until('the change', () => page.evaluate(`changed.size > 0`));
    await sleep(300);
    assert.deepEqual(await page.evaluate('[...changed]'), ['few']);
    assert.ok(await page.evaluate('reads') <= 3 * 4, 'only the cells of that pane are measured');
    clean(page);
  },

  async 'a large group draws in time'() {
    const types = [
      (i, time) => ({ type: 'progress', value: { value: 40 + i, total: 200 }, samples: Array.from({ length: 60 }, (_, n) => [at(time, (n - 60) * 1000), n * 0.66]) }),
      (i, time) => ({ type: 'counter', value: { value: 1000 + i }, samples: Array.from({ length: 60 }, (_, n) => [at(time, (n - 60) * 1000), n % 7]) }),
      (i) => ({ type: 'status', value: { state: ['ok', 'running', 'warn', 'error'][i % 4], text: 'All checks passed' } }),
      () => ({ type: 'text', value: { value: 'Run the checks, then publish the report' } }),
      (i, time) => ({ type: 'timer', value: { running: true, started: at(time, -i * 1370 - 300), elapsed_ms: 0 } }),
    ];
    // The expected maximum, then the limits of the server.
    for (const [tabs, registers, limit] of [[30, 32, 50], [100, 100, 100]]) {
      const page = await open('big/', { ready: 'true', rewrite: withTabs((time) => Object.fromEntries(Array.from({ length: tabs }, (_, t) => [
        `big.t${100 + t}`, Array.from({ length: registers }, (_, i) => ({ name: `r${i}`, ...types[(t + i) % types.length](i, time) }))])),
      { sources: (time) => [{ name: 'build', last_seen: at(time, 0), ended: false }] }) });
      await until('all cells', () => page.evaluate(`document.querySelectorAll('.cell').length === ${tabs * registers}`), 30_000);
      const [first, still, change, second, some] = await page.evaluate(`(async () => {
        const { createGroup } = await import('./group.js');
        const { EMPTY } = await import('./store.js');
        const state = await (await fetch('api/state')).json();
        const list = state.tabs;
        const root = document.createElement('section');
        document.getElementById('Group').replaceWith(root);
        root.id = 'Group';
        const part = createGroup(root, () => {}, () => {});
        let now = Date.parse(state.server_time);
        const draw = (tabs) => {
          const began = performance.now();
          part.update({ state: { ...state, tabs }, tab: null, group: { name: 'big', tabs }, notice: '', stay: false, live: true, now, since: null });
          part.measure();
          root.getBoundingClientRect(); // With the layout.
          return performance.now() - began;
        };
        const middle = (times) => times.sort((a, b) => a - b)[times.length >> 1];
        const wait = () => new Promise((resolve) => requestAnimationFrame(() => setTimeout(resolve)));
        const first = draw(list);
        const still = [], change = [], second = [], some = [];
        for (let i = 0; i < 15; i++) {
          await wait();
          now += 1; // Nothing changed.
          still.push(draw(list));
          await wait();
          const at = i % list.length;
          const tab = list[at];
          const registers = tab.registers.map((register) => register.type === 'counter' ? { ...register, value: { value: 5000 + i } } : register);
          list[at] = { ...tab, registers };
          change.push(draw([...list]));
        }
        for (let i = 0; i < 5; i++) {
          await wait();
          now += 1000; // Each pane has a clock.
          second.push(draw([...list]));
        }
        draw(list);
        for (let i = 0; i < 9; i++) {
          await wait();
          now += 100; // Some clocks have a new second, in most panes.
          some.push(draw(list));
        }
        return [first, middle(still), middle(change), middle(second), middle(some)];
      })()`);
      console.log(`    ${tabs} tabs of ${registers} registers: the first ${first.toFixed(0)} ms, nothing changed ${still.toFixed(1)} ms, `
        + `one tab changed ${change.toFixed(1)} ms, a second of all clocks ${second.toFixed(1)} ms, `
        + `some clocks ${some.toFixed(1)} ms`);
      if (tabs === 30) assert.ok(change < limit / 2 && second < limit, 'a drawing uses less than half of the 100 ms that it has');
      else assert.ok(change < limit, 'also at the limits, a change is drawn in time');
      assert.ok(some < 50, 'clocks with different seconds use less than half of the time');
      assert.ok(still < second / 5, 'a drawing without a change costs little');
      clean(page);
      await browser.closePages();
    }
  },

  // This test and the next start the server again, so they are the last.
  async 'after a restart of the server the page waits for the group'() {
    await count('back.a/x');
    const page = await open('back/');
    await stop();
    await until('the page is not live', () => page.evaluate(`document.body.classList.contains('old')`));
    assert.deepEqual(await page.evaluate(`[getComputedStyle(document.getElementById('Group')).opacity, getComputedStyle(document.querySelector('.cell .remove')).visibility, document.title]`),
      ['0.55', 'hidden', 'Stiggle (not live)']);
    await headings(page, 'a');
    await start(base.slice('http://'.length));
    await become(page, { address: '#back/', current: '', notice: 'Tab or group not found', shows: 'Tools,Empty' });
    await count('other/x');
    await become(page, { address: '#back/', current: 'other', notice: 'Tab or group not found', shows: TAB });
    await count('back.b/x');
    await become(page, group('#back/', 'back'));
    await count('back.a/x');
    await headings(page, 'a,b');
    assert.equal(await page.evaluate(`document.body.classList.contains('old')`), false);
  },

  async 'the division and the log keep their places while the group is open'() {
    // One source can send 20 lines each second.
    for (let i = 0; i < 80; i++) await send('POST', 'div.a/log', { text: `Line ${i}`, source: `s${i % 8}` });
    await count('div.a/x');
    await count('div.b/x');
    const page = await open('div.a', { ready: `document.querySelectorAll('#Log .line').length === 80` });
    await page.evaluate(`document.getElementById('Split').position = 40; 0`);
    await sleep(300);
    await page.evaluate(`document.getElementById('Log').scrollTop = 300; 0`);
    await sleep(300);
    const place = `[Math.round(document.getElementById('Registers').getBoundingClientRect().height), Math.round(document.getElementById('Log').scrollTop)]`;
    const before = await page.evaluate(place);
    await go(page, 'div/');
    await headings(page, 'a,b');
    await log('div.a', 'A new line');
    await page.evaluate('history.back()');
    await become(page, { address: '#div.a', current: 'div,a', notice: '', shows: TAB });
    await sleep(300);
    assert.deepEqual(await page.evaluate(place), before);
    assert.equal(await page.evaluate(`document.querySelector('.newest button').textContent`), '↓ 1 new line');
    clean(page);
  },
};

// The examples are for a person. They check nothing.
function example(tabs) {
  const samples = (time, last) => Array.from({ length: 30 }, (_, n) => [at(time, (n - 29) * 4000), Math.round(last * (0.4 + 0.6 * n / 29 + 0.05 * Math.sin(n)))]);
  const kinds = {
    files: (time) => ({ type: 'progress', value: { value: 36, total: 80 }, samples: samples(time, 36) }),
    rows: (time) => ({ type: 'counter', value: { value: 12_768 }, samples: samples(time, 12_768) }),
    checks: () => ({ type: 'status', value: { state: 'ok', text: 'All passed' } }),
    review: () => ({ type: 'status', value: { state: 'blocked', text: 'Select a schema for the report' } }),
    upload: () => ({ type: 'status', value: { state: 'error', text: 'The disk is full' }, source: 'copy' }),
    elapsed: (time) => ({ type: 'timer', value: { running: true, started: at(time, -754_000), elapsed_ms: 0 } }),
    deadline: (time) => ({ type: 'countdown', value: { deadline: at(time, 1_860_000) } }),
    stage: () => ({ type: 'text', value: { value: 'Run the checks, then publish the report' } }),
  };
  const all = [
    ['ingest', 'files:large rows:medium review:medium elapsed stage deadline'],
    ['report', 'review:wide files checks'],
    ['deploy', 'upload:medium elapsed deadline'],
    ['tests', 'files rows checks upload elapsed deadline stage review files rows checks stage'],
    ['docs', 'files:wide stage:wide'],
    ['archive', ''],
    ['backup', 'files'],
    ['lint', 'checks rows'],
    ['mirror', 'rows:large files:large'],
    ['search', 'rows files checks elapsed'],
    ['translate', 'files stage'],
    ['website', 'checks:large files:medium rows:medium stage:wide'],
  ].slice(0, tabs);
  return withTabs((time) => Object.fromEntries(all.map(([tab, list]) => [`pipeline.${tab}`, list.split(' ').filter(Boolean).map((text, i) => {
    const [name, size = null] = text.split(':');
    return { name: i > 7 ? `${name}-2` : name, size, updated: at(time, name === 'upload' ? -900_000 : -4000), ...kinds[name](time) };
  })])), { sources: (time) => [{ name: 'build', last_seen: at(time, 0), ended: false }, { name: 'copy', last_seen: at(time, -900_000), ended: false }] });
}

async function screenshots() {
  for (const tabs of [2, 4, 12]) {
    const page = await open('pipeline/', { rewrite: example(tabs) });
    for (const theme of ['dark', 'light']) {
      await page.theme(theme);
      for (const [width, height] of [[1440, 900], [390, 844]]) {
        await resize(page, width, height);
        await page.call('Emulation.setTouchEmulationEnabled', { enabled: width === 390 });
        await sleep(400);
        writeFileSync(path.join(shots, `group-${tabs}-${width}-${theme}.png`), await page.screenshot());
      }
    }
    // All of the group, for a person who does not scroll.
    if (tabs === 12) {
      await resize(page, 1440, 1900);
      await sleep(400);
      writeFileSync(path.join(shots, 'group-12-1440-all.png'), await page.screenshot());
    }
    await browser.closePages();
  }
}

const only = process.env.ONLY; // A part of a name, to run some of the tests.
try {
  execFileSync('go', ['build', '-o', program, '.'], { cwd: path.join(import.meta.dirname, '../../..'), stdio: 'inherit' });
  await start('127.0.0.1:0');
  browser = await launch();
  await count('solo/x');
  for (const [name, run] of Object.entries(tests)) {
    if (only && !name.includes(only)) continue;
    try {
      await run();
      console.log(`ok   ${name}`);
    } catch (err) {
      process.exitCode = 1;
      console.log(`FAIL ${name}\n${err.stack}`);
      await browser.report();
    }
    await browser.closePages();
  }
  if (shots) await screenshots();
} finally {
  await browser?.close();
  await stop();
  rmSync(work, { recursive: true, force: true });
}
