import assert from 'node:assert/strict';
import { test } from 'node:test';
import { knownUntil, staleSources } from '../static/stale.js';

const START = Date.parse('2026-01-01T00:00:00Z');
const at = (seconds) => START + seconds * 1000;
const source = (name, seen = 0, ended = false) => ({ name, last_seen: new Date(at(seen)).toISOString(), ended });
const register = (name, by, updated = 0, more = {}) => ({
  name, source: by, updated: new Date(at(updated)).toISOString(), type: 'counter', value: { value: 1 }, ...more,
});
const status = (name, by, state) => register(name, by, 0, { type: 'status', value: { state, text: '' } });
const tab = (sources, registers = []) => ({ name: 'a', sources, registers, log: [] });
const view = (seconds, since = null, stale = 60) => ({
  state: { stale_seconds: stale }, now: at(seconds), since: since === null ? null : at(since),
});
const names = (...args) => [...staleSources(...args).keys()];

test('a source is stale from the end of the stale time', () => {
  const one = tab([source('s')]);
  assert.deepEqual(names(view(59.999), one), []);
  assert.deepEqual([...staleSources(view(60), one)], [['s', at(60)]]);
  assert.deepEqual([...staleSources(view(5000), one)], [['s', at(60)]], 'the start does not move');
  assert.deepEqual(names(view(1, null, 0.5), one), ['s'], 'the stale time can be a part of a second');
});

test('silence belongs to the source, not to a register', () => {
  const registers = [register('old', 's', 0), register('new', 's', 50), register('other', 't', 0)];
  assert.deepEqual(names(view(70), tab([source('s', 50), source('t')], registers)), ['t']);
});

test('a blocked status keeps only its own source from stale (T23)', () => {
  const sources = [source('s'), source('t')];
  assert.deepEqual(names(view(70), tab(sources, [register('files', 's'), status('state', 's', 'blocked')])), ['t']);
  assert.deepEqual(names(view(70), tab(sources, [status('state', 's', 'error')])), ['s', 't']);
  const text = register('note', 's', 0, { type: 'text', value: { value: 'blocked', state: 'blocked' } });
  assert.deepEqual(names(view(70), tab(sources, [text])), ['s', 't'], 'only a status can be blocked');
});

test('a source that ended is not stale, and one that continues can be again (T24, T26)', () => {
  assert.deepEqual(names(view(5000), tab([source('s', 0, true)])), []);
  assert.deepEqual(names(view(100), tab([source('s', 50)])), []);
  assert.deepEqual(names(view(110), tab([source('s', 50)])), ['s']);
});

test('without a connection nothing new becomes stale, and what was stale stays', () => {
  const two = tab([source('s'), source('t', 30)]);
  assert.deepEqual(names(view(5000, 70), two), ['s']);
  assert.deepEqual(names(view(5000), two), ['s', 't']);
  assert.deepEqual([knownUntil(view(5000, 70)), knownUntil(view(5000))], [at(70), at(5000)]);
});

test('what a different server sends is not stale and not a fault', () => {
  const registers = [register('odd', 'nobody', 0, { type: 'status', value: null })];
  assert.deepEqual(names(view(5000), tab([], registers)), []);
  assert.deepEqual(names({ state: {}, now: at(5000), since: null }, tab([source('s')], registers)), []);
  assert.deepEqual(names(view(5000), tab([{ name: 's', last_seen: null, ended: false }])), []);
  assert.deepEqual(names(view(70), tab([source('__proto__')], [status('x', 'constructor', 'blocked')])), ['__proto__']);
});
