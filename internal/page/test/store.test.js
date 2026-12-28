import assert from 'node:assert/strict';
import { test } from 'node:test';
import { EMPTY, apply, load } from '../static/store.js';

const register = (name, order, value = 1) => ({
  name, type: 'counter', order, size: null, source: 's', updated: '2026-01-01T00:00:00Z', value: { value }, samples: [],
});
const line = (id, text = 'x') => ({ id, time: '2026-01-01T00:00:00Z', source: 's', level: 'info', text });
const source = (name, ended = false) => ({ name, last_seen: '2026-01-01T00:00:00Z', ended });
const tab = (name, parts = {}) => ({ name, sources: [], registers: [], log: [], ...parts });
const state = (seq, ...tabs) => ({ seq, server_time: '2026-01-01T00:00:00Z', stale_seconds: 600, tabs, removed: [] });
const copy = (value) => JSON.parse(JSON.stringify(value));

function applyAll(from, ...events) {
  return events.reduce((now, event, i) => apply(now, { seq: from.seq + i + 1, ...event }), from);
}

test('events give the same state as a new load', () => {
  const got = applyAll(
    state(4, tab('m')),
    { kind: 'register', tab: 'z', register: register('b', 1) },
    { kind: 'register', tab: 'a.b', register: register('second', 2) },
    { kind: 'register', tab: 'a.b', register: register('first', 1) },
    { kind: 'source', tab: 'a.b', source: source('t') },
    { kind: 'source', tab: 'a.b', source: source('s') },
    { kind: 'log', tab: 'a.b', log: line(7) },
    { kind: 'register', tab: 'a.b', register: register('second', 2, 5) },
    { kind: 'source', tab: 'a.b', source: source('t', true) },
    { kind: 'log', tab: 'm', log: line(8) },
    { kind: 'log_cleared', tab: 'm' },
    { kind: 'register', tab: 'm', register: register('gone', 1) },
    { kind: 'register_removed', tab: 'm', name: 'gone' },
    { kind: 'tab_removed', tab: 'z' },
  );
  assert.deepEqual(got.removed, ['z']);
  assert.deepEqual({ ...got, removed: [] }, state(17,
    tab('a.b', {
      sources: [source('s'), source('t', true)],
      registers: [register('first', 1), register('second', 2, 5)],
      log: [line(7)],
    }),
    tab('m'),
  ));
});

test('an event that the state contains changes nothing, and a missing event gives null', () => {
  const now = state(5, tab('a'));
  assert.equal(apply(now, { seq: 5, kind: 'tab_removed', tab: 'a' }), now);
  assert.equal(apply(now, { seq: 7, kind: 'tab_removed', tab: 'a' }), null);
});

test('the removal of a tab that is not there makes no tab', () => {
  assert.deepEqual(applyAll(state(1), { kind: 'tab_removed', tab: 'a' }).tabs, []);
});

test('an event of an unknown kind is not a missing event', () => {
  const now = applyAll(state(1), { kind: 'later', tab: 'a' }, { kind: 'log', tab: 'a', log: line(1) });
  assert.equal(now.seq, 3);
  assert.equal(now.tabs[0].log.length, 1);
});

test('the log keeps the last 500 lines', () => {
  const now = applyAll(state(0), ...Array.from({ length: 503 }, (_, i) => ({ kind: 'log', tab: 'a', log: line(i + 1) })));
  assert.deepEqual([now.tabs[0].log.length, now.tabs[0].log[0].id, now.tabs[0].log.at(-1).id], [500, 4, 503]);
});

test('an event makes new objects only for what changed', () => {
  const before = state(1, tab('a', { registers: [register('x', 1), register('y', 2)], log: [line(1)] }), tab('b'));
  const saved = copy(before);
  const now = applyAll(before, { kind: 'register', tab: 'a', register: register('x', 1, 2) });
  assert.deepEqual(before, saved);
  assert.notEqual(now.tabs[0], before.tabs[0]);
  assert.equal(now.tabs[0].registers[1], before.tabs[0].registers[1]);
  assert.equal(now.tabs[0].log, before.tabs[0].log);
  assert.equal(now.tabs[1], before.tabs[1]);
});

test('a new load keeps the objects that are the same', () => {
  const before = state(9, tab('a', { registers: [register('x', 1), register('y', 2)], log: [line(1), line(2)] }), tab('b', { log: [line(3)] }));
  const reply = copy(before);
  reply.seq = 2; // The server started again.
  reply.tabs[0].registers[0].value.value = 7;
  reply.tabs[0].log[1].text = 'a different line with the same id';
  const now = load(before, reply);
  assert.deepEqual(now, reply);
  assert.equal(now.tabs[1], before.tabs[1]);
  assert.equal(now.tabs[0].registers[1], before.tabs[0].registers[1]);
  assert.equal(now.tabs[0].log[0], before.tabs[0].log[0]);
  assert.notEqual(now.tabs[0].log[1], before.tabs[0].log[1]);
});

test('the state tells a tab that was removed from a tab that is only missing', () => {
  const now = applyAll(state(1, tab('a'), tab('b')), { kind: 'tab_removed', tab: 'a' });
  assert.deepEqual(now.removed, ['a']);
  const later = load(now, { ...state(1), removed: undefined });
  assert.deepEqual([later.tabs, later.removed], [[], []]);
});

test('names that are special in JavaScript are only names', () => {
  const now = applyAll(load(EMPTY, state(0)), ...['__proto__', 'constructor', 'toString'].map((name, i) => (
    { kind: 'register', tab: name, register: register(name, i + 1) })));
  assert.deepEqual(now.tabs.map((t) => t.name), ['__proto__', 'constructor', 'toString']);
  assert.deepEqual(load(now, copy(now)), now);
  assert.equal({}.name, undefined);
});
