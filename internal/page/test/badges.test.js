import assert from 'node:assert/strict';
import { test } from 'node:test';
import { badgeText, countBlocked, countTab, sum } from '../static/badges.js';

const START = Date.parse('2026-01-01T00:00:00Z');
const source = (name, ended = false) => ({ name, last_seen: new Date(START).toISOString(), ended });
const register = (by, type = 'counter', value = { value: 1 }) => ({ name: 'r', source: by, type, value });
const status = (by, state) => register(by, 'status', { state, text: '' });
const tab = (sources, ...registers) => ({ name: 'a', sources, registers, log: [] });
const view = (seconds, since = null) => ({ state: { stale_seconds: 60 }, now: START + seconds * 1000, since });

test('only the states blocked and error have a number', () => {
  const states = ['idle', 'running', 'ok', 'warn', 'error', 'blocked', 'error', 'new'];
  const one = tab([source('s')], register('s'), ...states.map((state) => status('s', state)));
  assert.deepEqual(countTab(view(0), one), { blocked: 1, error: 2, stale: 0 });
});

test('all registers of a silent source are stale, from the end of the stale time (T22)', () => {
  const one = tab([source('s'), source('done', true)], register('s'), status('s', 'ok'), register('done'));
  assert.equal(countTab(view(59.999), one).stale, 0);
  assert.equal(countTab(view(60), one).stale, 2);
  assert.equal(countTab(view(5000, START + 59_000), one).stale, 0, 'without a connection nothing new is stale');
});

test('a stale register in state error counts in both numbers', () => {
  assert.deepEqual(countTab(view(60), tab([source('s')], status('s', 'error'))), { blocked: 0, error: 1, stale: 1 });
});

test('a blocked source is not stale, and its other registers are not', () => {
  const one = tab([source('s'), source('t')], status('s', 'blocked'), status('s', 'error'), register('t'));
  assert.deepEqual(countTab(view(60), one), { blocked: 1, error: 1, stale: 1 });
});

test('a group has the sums (T25), and the title has all that is blocked', () => {
  assert.deepEqual(sum([{ blocked: 1, error: 2, stale: 0 }, { blocked: 3, error: 0, stale: 40 }]), { blocked: 4, error: 2, stale: 40 });
  assert.deepEqual(sum([]), { blocked: 0, error: 0, stale: 0 });
  assert.equal(countBlocked([tab([], status('s', 'blocked'), status('s', 'error')), tab([]), tab([], status('t', 'blocked'))]), 2);
});

test('a value or a type that is not known has no number and is not a fault', () => {
  const one = tab([], register('s', 'status', null), register('s', 'status', {}), register('s', 'text', { value: 'x', state: 'error' }),
    register('s', 'text', { value: 'x', state: 'blocked' }), register('__proto__', 'odd', 7));
  assert.deepEqual(countTab(view(5000), one), { blocked: 0, error: 0, stale: 0 });
  assert.equal(countBlocked([one]), 0);
});

test('the words of a number', () => {
  assert.deepEqual([badgeText('blocked', 2), badgeText('error', 1), badgeText('error', 2), badgeText('stale', 1)],
    ['2 blocked', '1 error', '2 errors', '1 stale']);
});
