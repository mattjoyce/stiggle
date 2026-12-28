// Register sizes in a real Chrome with a Stiggle server on its own port.
//
//   node internal/page/test/browser-sizes.js [directory for screenshots]
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { launch, until } from './chrome.js';

const shots = process.argv[2];
if (shots) mkdirSync(shots, { recursive: true });
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-sizes-'));
const program = path.join(work, process.platform === 'win32' ? 'stiggle.exe' : 'stiggle');
const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !name.startsWith('STIGGLE_')));
let server;
let base;
let browser;

async function send(where, body, method = 'PUT') {
  const reply = await fetch(`${base}/api/tabs/${where}`, { method, body: JSON.stringify({ source: 'build', ...body }) });
  assert.equal(reply.status, 200, await reply.clone().text());
}

const widgets = [
  ['files', { type: 'progress', value: 36, total: 80 }],
  ['rows', { type: 'counter', set: 768 }],
  ['checks', { type: 'status', state: 'ok', text: 'All passed' }],
  ['elapsed', { type: 'timer', action: 'start' }],
  ['review', { type: 'countdown', seconds: 7200 }],
  ['stage', { type: 'text', value: 'Run checks then publish the report. '.repeat(12).trim() }],
];
const mixed = [
  [0, 'small'], [1, 'wide'], [2, 'large'], [3, 'medium'],
  [1, 'wide', 'jobs'], [4, 'small'], [5, 'small'],
];

async function seed() {
  for (const [i, size, alias] of mixed) {
    const [name, body] = widgets[i];
    await send(`mixed/reg/${alias ?? name}`, { ...body, size });
  }
  for (const value of [880, 980, 1234]) {
    await send('mixed/reg/rows', { type: 'counter', set: value, size: 'wide' });
  }
  await send('mixed/log', { level: 'info', text: 'Loaded input for the example build.' }, 'POST');
  await send('mixed/log', { level: 'info', text: 'Checks passed. The report is queued.' }, 'POST');

  for (const [name, body] of widgets) await send(`compact/reg/${name}`, { ...body, size: 'small' });
  await send('compact/reg/big-rows', { ...widgets[1][1], size: 'large' });
  await send('compact/reg/big-stage', { ...widgets[5][1], size: 'wide' });
  for (const count of [1, 3, 9, 40]) {
    for (let i = 0; i < count; i++) {
      const [name, body] = widgets[i % widgets.length];
      await send(`auto-${count}/reg/${name}-${i + 1}`, body);
    }
  }
  for (const [i, size] of ['small', 'medium', 'large', 'wide'].entries()) {
    await send(`numbers/reg/n${i}`, { type: 'counter', set: i < 2 ? 1234567 : 123456789, size });
  }
  await send('numbers/reg/words', { ...widgets[5][1], size: 'wide' });
  for (let i = 0; i < 15; i++) await send(`numbers/reg/z${i}`, { type: 'counter', set: 999999, size: 'small' });
  // T28 also goes through the command that the writer uses.
  execFileSync(program, ['counter', 'one', 'set', '42', '--tab', 'half', '--size', 'wide'], {
    cwd: work, env: { ...env, STIGGLE_URL: base }, stdio: 'inherit',
  });
}

const ready = (count) => `document.getElementById('Connection').hidden &&
  document.querySelectorAll('.register-grid .cell').length === ${count}`;
async function resize(page, width, height) {
  await page.call('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile: false });
  await until(`the ${width}px viewport`, () => page.evaluate(
    `innerWidth === ${width} && document.querySelector('.register-viewport').clientWidth >= ${width - 24}`));
}
const aside = (page) => page.evaluate(`(async () => {
  const split = document.getElementById('Split');
  document.querySelector('#Tools wa-button').click();
  await split.updateComplete;
  split.position = 10;
})()`);

async function show(tab, count, options) {
  const page = await browser.open(`${base}/#${tab}`, options);
  await until(`${count} registers in ${tab}`, () => page.evaluate(ready(count)));
  return page;
}

// Return fractional positions from the actual rectangles. Use the entire
// width and height of the grid, including its empty cells.
const measure = (page, panes) => page.evaluate(`(() => {
  const viewport = document.querySelector('.register-viewport');
  const grid = viewport.firstElementChild.getBoundingClientRect();
  const row = grid.height / (${panes} * 4);
  const column = grid.width / 4;
  const round = (n) => Math.round(n * 100) / 100;
  const cells = [...viewport.querySelectorAll('.cell')].map((cell) => {
    const box = cell.getBoundingClientRect();
    return [cell.querySelector('.name').textContent,
      ...[(box.left - grid.left) / column, (box.top - grid.top) / row, box.width / column, box.height / row].map(round)];
  });
  return { cells, width: grid.width, height: grid.height, visible: viewport.clientHeight,
    visibleWidth: viewport.clientWidth, scrollHeight: viewport.scrollHeight };
})()`);

const mixture = [
  ['files', 0, 0, 1, 1], ['rows', 2, 0, 2, 4], ['checks', 0, 2, 2, 2], ['elapsed', 1, 0, 1, 2],
  ['jobs', 0, 4, 2, 4], ['review', 0, 1, 1, 1], ['stage', 2, 4, 1, 1],
];

const tests = {
  async 'T27: the same cells and panes at three window sizes and a narrow division'() {
    const page = await show('mixed', mixed.length);
    const heights = [];
    for (const [width, height] of [[1440, 940], [900, 740], [390, 844]]) {
      await resize(page, width, height);
      const actual = await measure(page, 2);
      assert.deepEqual(actual.cells, mixture, `${width} × ${height}`);
      assert.ok(actual.height > actual.visible && actual.scrollHeight >= Math.floor(actual.height));
      heights.push(actual.height);
    }
    assert.ok(new Set(heights).size > 1, 'pixels change');
    await resize(page, 900, 740);
    await aside(page);
    await until('the register viewport is narrow', async () => {
      const actual = await measure(page, 2);
      return actual.visibleWidth < actual.width && actual.visibleWidth < 100;
    });
    assert.deepEqual((await measure(page, 2)).cells, mixture);
    await page.evaluate("localStorage.removeItem('stiggle.split')");
    assert.deepEqual(page.problems, []);
  },

  async 'T28: --size wide uses half of the pane'() {
    const page = await show('half', 1);
    await resize(page, 1440, 940);
    const actual = await measure(page, 1);
    assert.deepEqual(actual.cells, [['one', 0, 0, 2, 4]]);
    assert.ok(Math.abs(actual.height - actual.visible) < 1, 'the pane fills the viewport');
    assert.equal(actual.scrollHeight, actual.visible);
    assert.deepEqual(page.problems, []);
  },

  async 'T29: three un-sized registers use one eighth each'() {
    const page = await show('auto-3', 3);
    assert.deepEqual((await measure(page, 1)).cells, [
      ['files-1', 0, 0, 1, 2], ['rows-2', 1, 0, 1, 2], ['checks-3', 0, 2, 1, 2],
    ]);
    assert.deepEqual(page.problems, []);
  },

  async 'small widgets are readable on a phone and larger widgets use their space'() {
    const page = await show('compact', 8, { rewrite: ({ url, body }) => {
      if (!url.endsWith('/api/state')) return;
      const state = JSON.parse(body);
      const files = state.tabs.find(({ name }) => name === 'compact').registers[0];
      const now = Date.parse(state.server_time);
      files.samples = [24, 30, 36].map((value, i) => [new Date(now - 3000 * (2 - i)).toISOString(), value]);
      return { body: JSON.stringify(state) };
    } });
    await resize(page, 390, 790);
    await page.call('Emulation.setTouchEmulationEnabled', { enabled: true });
    await until('estimate and rate appear', () => page.evaluate(`document.querySelector('.progress .left').textContent.endsWith(' left') &&
      document.querySelector('.progress .rate').textContent.length > 0`));
    const visible = await page.evaluate(`(() => {
      const viewport = document.querySelector('.register-viewport');
      const check = (cell) => {
        const card = cell.querySelector('.card');
        const frame = card.getBoundingClientRect();
        return [...card.querySelectorAll('.head > *, .value, .note, .left, .count, .rate, .clock + .foot')].flatMap((part) => {
          const box = part.getBoundingClientRect();
          const size = parseFloat(getComputedStyle(part).fontSize);
          const cuts = part.scrollWidth > part.clientWidth || part.scrollHeight > part.clientHeight + 5;
          return !part.textContent || (size >= 12 && (!cuts || cell.matches('.text') && part.matches('.value')) &&
            box.top >= frame.top && box.bottom <= frame.bottom && box.right <= frame.right) ? [] : [part.textContent];
        });
      };
      const small = [...viewport.querySelectorAll('.cell')].slice(0, 6);
      return { cuts: small.flatMap(check), x: viewport.scrollWidth - viewport.clientWidth,
        sizes: small.map((cell) => [cell.clientWidth, cell.clientHeight]) };
    })()`);
    assert.deepEqual(visible.cuts, []);
    assert.equal(visible.x, 0, 'a 390px screen shows all four columns');
    assert.ok(visible.sizes.every(([width, height]) => width >= 92 && height >= 120));
    const bodySizes = `[...document.querySelectorAll('.cell')].map((cell) => [
      parseFloat(getComputedStyle(cell.querySelector('.value')).fontSize),
      cell.querySelector('.trend')?.getBoundingClientRect().height,
      cell.querySelector('.value').clientHeight,
    ])`;
    await resize(page, 1440, 940);
    const sizes = await page.evaluate(bodySizes);
    assert.ok(sizes[6][0] > sizes[1][0], 'large numbers use a larger font');
    assert.ok(sizes[6][1] > sizes[1][1], 'the large counter uses a higher trend line');
    assert.ok(sizes[7][2] > sizes[5][2], 'a wide text can show more lines');

    await resize(page, 390, 790);
    await page.evaluate("document.getElementById('Split').position = 10");
    await until('the divider makes a short viewport', async () => (await measure(page, 2)).visible < 100);
    const short = await measure(page, 2);
    assert.ok(short.height >= 960 && short.scrollHeight >= short.height, 'both panes keep their minimum row height');
    await page.evaluate("localStorage.removeItem('stiggle.split')");
    assert.deepEqual(page.problems, []);
  },

  async 'each tab keeps its own scroll position'() {
    const page = await show('auto-40', 40);
    await resize(page, 320, 700); // Narrower than a pane.
    const go = async (tab, count) => {
      await page.evaluate(`location.hash = '#${tab}'; 0`);
      await until(tab, () => page.evaluate(`document.querySelectorAll('#Registers .cell').length === ${count}`));
      await page.evaluate('new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))).then(() => 0)');
      return page.evaluate(`[document.getElementById('Registers').scrollLeft, document.getElementById('Registers').scrollTop]`);
    };
    await page.evaluate(`document.getElementById('Registers').scrollTo(40, 500); 0`);
    assert.deepEqual(await go('numbers', 20), [0, 0], 'a tab that opens shows its first registers');
    await page.evaluate(`document.getElementById('Registers').scrollTo(17, 100); 0`);
    assert.deepEqual(await go('auto-40', 40), [40, 500]);
    assert.deepEqual(await go('numbers', 20), [17, 100]);
    assert.deepEqual(page.problems, []);
  },

  async 'usual numbers and a wide text fit on a phone, also with a large default font'() {
    const page = await show('numbers', 20);
    for (const width of [375, 390]) {
      await resize(page, width, 790);
      const cut = await page.evaluate(`[...document.querySelectorAll('.counter .value')].filter((part) => part.scrollWidth > part.clientWidth).map((part) => part.textContent)`);
      assert.deepEqual(cut, [], `${width} pixels`);
      assert.ok(await page.evaluate(`document.querySelector('.text .value').clientHeight`) >= 9 * 16, `a wide text at ${width} pixels uses its cell`);
    }
    await page.evaluate(`document.documentElement.style.fontSize = '20px'; 0`);
    assert.equal(await page.evaluate(`(() => { const part = document.getElementById('Registers'); return part.scrollWidth - part.clientWidth; })()`), 0);
    assert.deepEqual(page.problems, []);
  },

  async 'backfilled cells follow sequence in the keyboard and accessibility tree and keep their place on update'() {
    const page = await show('mixed', mixed.length);
    const names = mixture.map(([name]) => name);
    const { nodes } = await page.call('Accessibility.getFullAXTree');
    const byId = new Map(nodes.map((node) => [node.nodeId, node]));
    const list = nodes.find(({ role }) => role.value === 'list');
    const text = (item) => item.role.value === 'StaticText' ? item.name.value : (item.childIds ?? []).map((id) => text(byId.get(id))).find(Boolean);
    assert.deepEqual(list.childIds.map((id) => text(byId.get(id))), names);

    const remove = `document.activeElement.closest('.cell')?.querySelector('.name').textContent`;
    await page.evaluate(`document.querySelector('.cell .remove').focus()`);
    const order = [await page.evaluate(remove)];
    for (let i = 0; i < names.length * 2 && order.length < names.length; i++) {
      for (const type of ['keyDown', 'keyUp']) {
        await page.call('Input.dispatchKeyEvent', { type, key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9 });
      }
      const name = await page.evaluate(remove);
      assert.ok(name, 'focus stays in the register list');
      if (order.at(-1) !== name) order.push(name);
    }
    assert.deepEqual(order, names);
    await page.evaluate(`document.activeElement.blur(); window.kept = [...document.querySelectorAll('.cell')]; 0`);
    const before = await measure(page, 2);
    await send('mixed/reg/rows', { type: 'counter', set: 1536, size: 'wide' });
    await until('the new value is shown', () => page.evaluate(`kept[1].querySelector('.value').textContent === '1,536'`));
    assert.deepEqual(await measure(page, 2), before);
    assert.ok(await page.evaluate(`kept.every((cell, i) => cell === document.querySelectorAll('.cell')[i])`));
    assert.deepEqual(page.problems, []);
  },
};

async function screenshots() {
  for (const [tab, count] of [['mixed', mixed.length], ...[1, 3, 9, 40].map((n) => [`auto-${n}`, n])]) {
    const page = await show(tab, count);
    if (tab === 'mixed') await until('the status icon is drawn', () => page.evaluate(`!!document.querySelector('.status wa-icon').shadowRoot.querySelector('path')`));
    for (const theme of ['dark', 'light']) {
      await page.theme(theme);
      for (const [label, width, height] of [['wide', 1440, 940], ['390px', 390, 844]]) {
        await resize(page, width, height);
        await page.call('Emulation.setTouchEmulationEnabled', { enabled: width === 390 });
        await page.evaluate('new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
        writeFileSync(path.join(shots, `${tab}-${label}-${theme}.png`), await page.screenshot());
      }
    }
    await browser.closePages();
  }
}

try {
  execFileSync('go', ['build', '-o', program, '.'], { cwd: path.join(import.meta.dirname, '../../..'), stdio: 'inherit' });
  server = spawn(program, ['serve', '--addr', '127.0.0.1:0', '--db', 'sizes.db'], { cwd: work, env, stdio: ['ignore', 'pipe', 'inherit'] });
  const [line] = await once(server.stdout, 'data');
  base = String(line).match(/http:\/\/[\d.]+:\d+/)[0];
  await seed();
  browser = await launch();
  for (const [name, run] of Object.entries(tests)) {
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
  if (server && server.exitCode === null && server.signalCode === null) {
    const ended = once(server, 'exit');
    server.kill();
    await ended;
  }
  rmSync(work, { recursive: true, force: true });
}
