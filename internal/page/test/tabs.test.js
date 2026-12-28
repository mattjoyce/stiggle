import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pick as choose } from '../static/tabs.js';

const pick = (tabs, hash, shown, removed = []) => choose({ tabs, removed }, hash, shown).tab;
const list = (...names) => names.map((name) => ({ name }));

test('the address gives the tab with that exact name (T14)', () => {
  const tabs = list('__proto__', 'a', 'a.b', 'a.b.c', 'constructor', 'slash/');
  assert.equal(pick(tabs, '#a', null), tabs[1]);
  assert.equal(pick(tabs, '#%61%2Eb%2Ec', 'a'), tabs[3]);
  assert.equal(pick(tabs, '#__proto__', null), tabs[0]);
  assert.equal(pick(tabs, '#constructor', null), tabs[4]);
  assert.equal(pick(tabs, '#slash%2F', null), tabs[5]);
});

test('a group address gives the first tab, with only one level of groups', () => {
  const tabs = list('a', 'a.b', 'a.b.c', 'build.linux.arm', 'build.windows', 'solo');
  assert.equal(pick(tabs, '#a/', 'a.b'), tabs[0]);
  assert.equal(pick(tabs, '#build', 'a'), tabs[3]);
  assert.equal(pick(tabs, '#build/', 'build.windows'), tabs[3]);
  assert.equal(pick(tabs, '#a.b/', 'solo'), tabs[5]);
  assert.equal(pick(tabs, '#solo/', 'a'), tabs[0]);
});

test('an unresolved address can keep the view and resolve later', () => {
  const tabs = list('a', 'c');
  for (const hash of ['#late', '#job/', '#A', '#%', '#%C0%AF']) {
    assert.equal(pick(tabs, hash, 'c'), tabs[1]);
  }
  assert.equal(pick(list('a', 'c', 'late'), '#late', 'c').name, 'late');
  assert.equal(pick(list('a', 'c', 'job.first'), '#job/', 'c').name, 'job.first');
  assert.equal(pick([], '#late', null), null);
});

test('adding earlier tabs keeps the shown or addressed tab', () => {
  const tabs = list('a', 'job', 'job.first', 'job.second');
  assert.equal(pick(tabs, '', 'job.second'), tabs[3]);
  assert.equal(pick(tabs, '#job.second', 'job.second'), tabs[3]);
});

test('removal goes to the next or previous tab in the group, then to a nearby group', () => {
  const tabs = list('a', 'job', 'job.first', 'job.third', 'z');
  assert.equal(pick(tabs, '#job.second', 'job.second', ['job.second']), tabs[3]);
  assert.equal(pick(tabs, '#job.z', 'job.z', ['job.z']), tabs[3]);
  assert.equal(pick(tabs, '#job/', 'job.second', ['job.second']), tabs[1]);
  assert.equal(pick(tabs, '#job', 'job', ['job']), tabs[1]);
  assert.equal(pick(list('a', 'z'), '#job.first', 'job.first', ['job.first']).name, 'z');
  assert.equal(pick(list('a', 'z'), '#zz', 'zz', ['zz']).name, 'z');
  assert.equal(pick([], '#a', 'a', ['a']), null);
});

test('a tab that is only missing keeps its address, and comes back (T8)', () => {
  const state = (...names) => ({ tabs: list(...names), removed: [] });
  assert.deepEqual(choose(state(), '#job.two', 'job.two'), { tab: null, notice: 'Tab or group not found', stay: true });
  assert.deepEqual(choose(state('a'), '#job.two', 'job.two'), { tab: { name: 'a' }, notice: 'Tab or group not found', stay: true });
  assert.deepEqual(choose(state('a', 'job.two'), '#job.two', 'a'), { tab: { name: 'job.two' }, notice: '', stay: false });
});

test('an address without a slash waits for the tab, also when its group exists', () => {
  const state = (...names) => ({ tabs: list(...names), removed: [] });
  assert.deepEqual(choose(state('a.b'), '#a', 'a'), { tab: { name: 'a.b' }, notice: '', stay: true });
  assert.deepEqual(choose(state('a.a', 'a.b'), '#a', 'a.b'), { tab: { name: 'a.b' }, notice: '', stay: true });
  assert.deepEqual(choose(state('a.a', 'a.b'), '#a', null).tab, { name: 'a.a' });
  assert.deepEqual(choose({ ...state('a.a', 'a.d'), removed: ['a.c'] }, '#a', 'a.c').tab, { name: 'a.d' });
  assert.deepEqual(choose(state('a', 'a.b'), '#a', 'a.b'), { tab: { name: 'a' }, notice: '', stay: false });
});
