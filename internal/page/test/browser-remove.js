// Run with Node and Chrome: node internal/page/test/browser-remove.js [screenshot directory]
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { launch, until } from './chrome.js';

const shots = process.argv[2];
if (shots) mkdirSync(shots, { recursive: true });
const work = mkdtempSync(path.join(tmpdir(), 'stiggle-remove-'));
const program = path.join(work, process.platform === 'win32' ? 'stiggle.exe' : 'stiggle');
execFileSync('go', ['build', '-o', program, '.'], { cwd: path.join(import.meta.dirname, '../../..'), stdio: 'inherit' });
let server;
let base;
// Each start has a new database, so the server has no data.
let starts = 0;
async function start(address) {
  server = spawn(program, ['serve', '--addr', address, '--db', `${++starts}.db`], { cwd: work, stdio: ['ignore', 'pipe', 'inherit'] });
  const [line] = await once(server.stdout.setEncoding('utf8'), 'data');
  base = /http:\/\/[\d.:]*\d/.exec(line)[0];
}
let browser;
try {
  await start('127.0.0.1:0');
  const send = async (method, target, data) => {
    const reply = await fetch(`${base}/api/tabs/${target}`, { method, body: JSON.stringify({ source: 'worker', ...data }) });
    assert.equal(reply.status, 200);
  };
  const fill = async (...tabs) => {
    for (const tab of tabs) {
      for (const name of ['files', 'errors']) await send('PUT', `${tab}/reg/${name}`, { type: 'progress', value: 40, total: 200 });
      for (const text of ['one', 'two']) await send('POST', `${tab}/log`, { text });
    }
  };
  await fill('g.one', 'g.two', 'solo');
  browser = await launch();
  const page = await browser.open(`${base}/#g.one`);
  const second = await browser.open(`${base}/#g.one`);
  const names = `[...document.querySelectorAll('.cell .name')].map((name) => name.textContent).join()`;
  const both = async (what, expression) => {
    await until(what, () => page.evaluate(expression));
    await until(`${what} in the second page`, () => second.evaluate(expression));
  };
  const click = (selector) => page.evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
  const open = `document.querySelector('wa-dialog').open`;
  const shot = async (name) => {
    if (!shots) return;
    await new Promise((resolve) => setTimeout(resolve, 400)); // The dialog opens slowly.
    const { data } = await page.call('Page.captureScreenshot', { format: 'png' });
    writeFileSync(path.join(shots, `${name}.png`), Buffer.from(data, 'base64'));
  };

  await both('two registers', `${names} === 'files,errors'`);
  await click('.remove[aria-label="Remove files"]');
  await both('one register', `${names} === 'errors'`);
  assert.equal(await page.evaluate(open), false);
  console.log('ok   a register goes from each open page');

  await click('.remove-log');
  await until('the question', () => page.evaluate(open));
  await shot('question');
  await page.evaluate(`[...document.querySelectorAll('wa-dialog wa-button')].find((b) => b.textContent === 'Cancel').click()`);
  await until('no question', () => page.evaluate(`!${open}`));
  assert.equal(await page.evaluate(`document.querySelectorAll('#Log .line').length`), 2);
  const yes = `[...document.querySelectorAll('wa-dialog wa-button')].find((b) => b.textContent === 'Remove').click()`;
  await click('.remove-log');
  await until('the question', () => page.evaluate(open));
  await page.evaluate(yes);
  await both('no log lines', `document.querySelectorAll('#Log .line').length === 0`);
  await until('no question', () => page.evaluate(`!${open}`));
  assert.equal(await page.evaluate(`document.querySelector('${'.remove-log'}').disabled`), true);
  console.log('ok   the log asks first, and Cancel removes nothing');

  await click('.remove-log');
  assert.equal(await page.evaluate(open), false);
  await send('POST', 'g.one/log', { text: 'three' });
  await until('a line', () => page.evaluate(`document.querySelectorAll('#Log .line').length === 1`));
  await click('.remove-log');
  await until('the question', () => page.evaluate(open));
  await page.evaluate(`location.hash = '#g.two'`);
  await until('the other tab', () => page.evaluate(`document.querySelectorAll('#Log .line').length === 2`));
  await page.evaluate(yes);
  await until('no question', () => page.evaluate(`!${open}`));
  assert.equal(await page.evaluate(`document.querySelectorAll('#Log .line').length`), 2);
  await page.evaluate(`location.hash = '#g.one'`);
  await until('the log of the question is empty', () => page.evaluate(`document.querySelectorAll('#Log .line').length === 0 && location.hash === '#g.one'`));
  console.log('ok   a question keeps its target when the address changes');

  // The tab is removed and made again while the question is open. If the page
  // draws between the two, it goes to another tab, so each turn goes back.
  await fill('twin');
  for (const [button, other] of [['.remove-tab', false], ['.remove-log', false], ['.remove-tab', true]]) {
    await until('the tab', () => page.evaluate(`document.querySelectorAll('.cell').length === 2 && !document.querySelector('.remove-log').disabled && document.querySelector('.remove-tab wa-icon').label === 'Remove tab twin' || (location.hash = '#twin', false)`));
    // The page ignores a click between the removal and the next drawing.
    await until('the question', async () => await page.evaluate(open) || (await click(button), false));
    if (other) await send('PUT', 'another/reg/x', { type: 'counter', set: 1 });
    await send('DELETE', other ? 'another' : 'twin');
    if (!other) await fill('twin');
    if (other) await new Promise((resolve) => setTimeout(resolve, 500));
    else await until('no question', () => page.evaluate(`!${open}`));
  }
  assert.equal(await page.evaluate(open), true, 'the removal of another tab does not close the question');
  await page.evaluate(`[...document.querySelectorAll('wa-dialog wa-button')].find((b) => b.textContent === 'Cancel').click()`);
  await until('no question', () => page.evaluate(`!${open}`));
  await send('DELETE', 'twin');
  await page.evaluate(`location.hash = '#g.one'`);
  await until('tab g.one', () => page.evaluate(`document.querySelector('.remove-tab wa-icon').label === 'Remove tab g.one'`));
  console.log('ok   a question closes when its tab is removed');

  // The events come too late, so the page does not know that the tab is new.
  await page.evaluate(`{
    const real = ReadableStreamDefaultReader.prototype.read;
    const wait = new Promise((resolve) => { window.release = resolve; });
    ReadableStreamDefaultReader.prototype.read = async function read() { await wait; return real.call(this); };
  }`);
  await fill('late');
  await page.evaluate(`location.hash = '#solo'`);
  await until('tab solo', () => page.evaluate(`document.querySelector('.remove-tab wa-icon').label === 'Remove tab solo'`));
  for (const button of ['.remove-tab', '.remove-log']) {
    await click(button);
    await until('the question', () => page.evaluate(open));
    await send('DELETE', 'solo');
    await fill('solo');
    await page.evaluate(yes);
    await until('the refusal', () => page.evaluate(`document.querySelector('.remove-message').textContent.includes('removed and made again')`));
    const { tabs } = await (await fetch(`${base}/api/state`)).json();
    assert.deepEqual(tabs.filter((tab) => tab.name === 'solo').map((tab) => [tab.registers.length, tab.log.length]), [[2, 2]]);
    await page.evaluate(`[...document.querySelectorAll('wa-dialog wa-button')].find((b) => b.textContent === 'Close').click()`);
    await until('no question', () => page.evaluate(`!${open}`));
  }
  await page.evaluate('release()');
  await send('DELETE', 'late');
  await until('the events', () => page.evaluate(`!document.querySelector('#Strip').textContent.includes('late')`));
  await page.evaluate(`location.hash = '#g.one'`);
  await until('tab g.one', () => page.evaluate(`document.querySelector('.remove-tab wa-icon').label === 'Remove tab g.one'`));
  console.log('ok   an old question does not remove a new tab');

  const strip = `[...document.querySelectorAll('#Strip a')].map((a) => a.textContent).join()`;
  for (const [want, group] of [['g,solo,all,two', true], ['solo', false]]) {
    await click('.remove-tab');
    await until('the question', () => page.evaluate(open));
    await page.evaluate(`${yes};${yes}`); // Two quick clicks.
    await both(`the strip is ${want}`, `${strip} === '${want}'`);
    await until('no question', () => page.evaluate(`!${open}`));
    assert.equal(await page.evaluate(`${strip}.includes('g,')`), group);
  }
  assert.equal(await page.evaluate(`document.querySelector('wa-dialog').label.includes('g.two')`), true);
  console.log('ok   a group goes with its last tab');

  await click('.remove-log');
  await until('the question', () => page.evaluate(open));
  // Without a drawing, the question must also close.
  await page.evaluate(`{
    const real = window.requestAnimationFrame;
    window.requestAnimationFrame = (step) => (step.name === 'draw' ? (window.held = step, 0) : real(step));
    window.release = () => { window.requestAnimationFrame = real; window.held?.(); };
  }`);
  server.kill();
  await once(server, 'exit');
  await until('a lost connection closes the question', () => page.evaluate(`!${open}`));
  assert.equal(await page.evaluate(`document.body.classList.contains('old')`), false);
  for (const selector of ['.remove-log', '.remove-tab', '.cell .remove']) {
    await click(selector);
    assert.equal(await page.evaluate(open), false, `${selector} does nothing on old values`);
  }
  await page.evaluate('release()');
  await start(base.slice('http://'.length));
  await fill('solo');
  await until('the page is live again', () => page.evaluate(`!document.body.classList.contains('old')`));
  console.log('ok   a lost connection closes a question');

  server.kill('SIGSTOP');
  await page.evaluate(`window.fetch = async () => { throw new Error('no answer'); }`);
  await click('.remove[aria-label="Remove files"]');
  await until('the fault', () => page.evaluate(`${open} && document.querySelector('.remove-message').textContent.includes('no answer')`));
  await shot('fault');
  server.kill('SIGCONT');
  assert.equal(await page.evaluate(names), 'files,errors');
  console.log('ok   a removal that fails says so');
} finally {
  await browser?.close();
  server?.kill('SIGKILL');
  rmSync(work, { recursive: true, force: true, maxRetries: 5 });
}
